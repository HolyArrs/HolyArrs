package importer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

var goneCases = []struct {
	name, file string
	good       int
	want       string
}{
	{"good enough", "present", 1, "in_library"},
	{"below good enough", "present", 0, "better_wanted"},
	{"file missing", "missing", 1, "better_wanted"},
}

func giveFile(t *testing.T, s *database.Store, file string, good int, ids ...int64) {
	t.Helper()
	qs := []string{fmt.Sprintf(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, added_at, origin, placed_by, state)
		SELECT '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', version_id, 'owned.mkv', '2026-01-01T00:00:00Z', 'imported', 'move', '%s' FROM slots WHERE id = %d`, file, ids[0])}
	for _, id := range ids {
		qs = append(qs, fmt.Sprintf("UPDATE slots SET file_id = (SELECT max(id) FROM files), good_enough = %d WHERE id = %d", good, id))
	}
	// An empty Library folder reads as a drive that is not mounted.
	var lib string
	if err := s.Read().QueryRow("SELECT path FROM library_folders LIMIT 1").Scan(&lib); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "other.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, q := range qs {
		if err := execSQL(s, q); err != nil {
			t.Fatal(err)
		}
	}
}

// Another app took the download's files: a good-enough copy rests.
func TestMovieFilesGoneRestsByTheFile(t *testing.T) {
	for _, c := range goneCases {
		t.Run(c.name, func(t *testing.T) {
			w := setup(t)
			giveFile(t, w.s, c.file, c.good, w.slotID)
			for _, q := range []string{"UPDATE downloaders SET protocol = 'usenet', adapter = 'sabnzbd'",
				fmt.Sprintf("UPDATE slots SET active_download_id = %d WHERE id = %d", w.dlID, w.slotID)} {
				if err := execSQL(w.s, q); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Remove(filepath.Join(w.dl, relName+".mkv")); err != nil {
				t.Fatal(err)
			}
			imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			var st string
			if err := w.s.Read().QueryRow("SELECT state FROM slots WHERE id = ?", w.slotID).Scan(&st); err != nil {
				t.Fatal(err)
			}
			if imp.Result[0].Outcome != "gone" || st != c.want {
				t.Fatalf("outcome %s, slot %s, want %s", imp.Result[0].Outcome, st, c.want)
			}
		})
	}
}

// The same for two episodes that share one File.
func TestShowFilesGoneRestsByTheFile(t *testing.T) {
	for _, c := range goneCases {
		t.Run(c.name, func(t *testing.T) {
			w := showSetup(t, []int{1, 2}, ep(1), ep(2))
			giveFile(t, w.s, c.file, c.good, w.slots[1], w.slots[2])
			if err := execSQL(w.s, "UPDATE downloaders SET protocol = 'usenet', adapter = 'sabnzbd'"); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(filepath.Join(w.dl, packName)); err != nil {
				t.Fatal(err)
			}
			if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err != nil {
				t.Fatal(err)
			}
			for _, n := range []int{1, 2} {
				if got := string(w.slot(t, n).State); got != c.want {
					t.Fatalf("E%d %s, want %s", n, got, c.want)
				}
			}
		})
	}
}
