package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Other work on files goes on while an archive is unpacked. When it changes
// where the movie goes, the import stops and the next one uses the new place.
func TestUnpackLeavesTheFilesFree(t *testing.T) {
	const placed = "Dune - Part Two (2024)/Dune - Part Two (2024) 1080p WEB.mkv"
	for _, c := range []struct {
		name  string
		moved bool // the import has to start again
		query string
	}{
		{"nothing changed", false, ""},
		{"path of the Library folder", true, "UPDATE library_folders SET path = ?"},
		{"folder of the movie", true, "UPDATE versions SET folder_name = ?"},
		{"look only", true, "UPDATE library_folders SET look_only = (? != '')"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeDisk(t, 10<<30)
			files := map[string][]byte{}
			for i := 1; i <= 4; i++ {
				b, err := os.ReadFile(filepath.Join("unrar", "testdata", "rar5-compressed", fmt.Sprintf("Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS.part%02d.rar", i)))
				if err != nil {
					t.Fatal(err)
				}
				files[fmt.Sprintf("Rel/%s.part%02d.rar", relName, i)] = b
			}
			w := packedWorld(t, files)
			newLib, ctx := mediaTemp(t), context.Background()
			value := newLib
			if c.name == "folder of the movie" {
				value = "Dune 2"
			}
			real, tries := extractCompressed, 0
			t.Cleanup(func() { extractCompressed = real })
			extractCompressed = func(ctx context.Context, first, dest string, limit int64) error {
				if tries++; tries == 1 {
					wait, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					unlock, err := w.s.LockFilesCtx(wait)
					if err != nil {
						t.Fatal("the files are held while the archive is unpacked")
					}
					defer unlock()
					if c.query != "" {
						if err := w.s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(c.query, value); return err }); err != nil {
							t.Fatal(err)
						}
					}
				}
				return real(ctx, first, dest, limit)
			}
			im := &Importer{Store: w.s}
			_, err := im.Import(ctx, w.dlID, false, domain.System)
			if c.moved != errors.Is(err, errChangedDuringUnpack) || !c.moved && err != nil {
				t.Fatalf("import: %v", err)
			}
			noLeftovers(t, w.dl)
			root, rel := w.lib, placed
			if c.moved {
				if entries, _ := os.ReadDir(w.lib); len(entries) > 0 {
					t.Fatalf("%d entries in the old place", len(entries))
				}
				_, err = im.Import(ctx, w.dlID, false, domain.System)
				switch c.name {
				case "look only":
					if !errors.Is(err, mediafiles.ErrLookOnly) {
						t.Fatalf("second import: %v", err)
					}
					return
				case "folder of the movie":
					rel = "Dune 2/Dune - Part Two (2024) 1080p WEB.mkv"
				default:
					root = newLib
				}
				if err != nil {
					t.Fatalf("second import: %v", err)
				}
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				t.Fatal(err)
			}
		})
	}
}
