package downloads

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// The unpacked copy kept for a file that waits goes when its download leaves
// HolyArrs, however it leaves: nothing can place the file any more.
func TestEndedDownloadDropsItsKeptUnpack(t *testing.T) {
	ctx := context.Background()
	remove := func(c RemoveChoice) func(*testing.T, *Manager, domain.Download, domain.Downloader) {
		return func(t *testing.T, m *Manager, d domain.Download, _ domain.Downloader) {
			if err := m.Remove(ctx, d.ID, c, domain.System, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, end := range map[string]func(*testing.T, *Manager, domain.Download, domain.Downloader){
		"removed":                   remove(RemoveChoice{InClient: InClientRemove}),
		"removed, left in client":   remove(RemoveChoice{InClient: InClientLeave}),
		"removed in the client":     func(_ *testing.T, m *Manager, d domain.Download, dr domain.Downloader) { m.finishedGone(ctx, dr, d) },
		"moved out of the category": func(_ *testing.T, m *Manager, d domain.Download, dr domain.Downloader) { m.movedOut(ctx, dr, d) },
		"seeding done": func(t *testing.T, m *Manager, d domain.Download, dr domain.Downloader) {
			e, err := m.engine(ctx, dr)
			if err != nil {
				t.Fatal(err)
			}
			m.removeSeeded(ctx, dr, e, d, Job{ID: d.ExternalID}, "ratio 1", false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, m := setup(t)
			root := importsFor(t, w, m)
			id := grabbed(t, w, m)
			finishWith(t, w, m, root, map[string][]byte{packedRel + "/" + packedRel + ".mkv": make([]byte, bigEnough)})
			d := w.download(t, id)
			dr := w.downloader(t, d.DownloaderID)
			kept := filepath.Join(root, fmt.Sprintf(".holyarrs-unpack-%d", id), "set0", "extra.mkv")
			other := filepath.Join(root, fmt.Sprintf(".holyarrs-unpack-%d9", id), "set0", "extra.mkv")
			for _, p := range []string{kept, other} {
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			imp := &mediafiles.Import{DownloadID: &id, FromPath: root, Kind: "episodes", Mode: "auto", State: "done",
				Plan: []mediafiles.PlanStep{{SourceFile: kept, TargetSlotIDs: []int64{}, Method: "skip", Why: []string{}, Unmatched: true}}, Result: []mediafiles.PlaceResult{}}
			if err := w.s.Write(ctx, func(tx *sql.Tx) error { _, err := database.Insert(tx, "imports", imp, domain.System); return err }); err != nil {
				t.Fatal(err)
			}
			end(t, m, d, dr)
			if st := w.download(t, id).State; st != "cleaned" {
				t.Fatalf("download %s", st)
			}
			if _, err := os.Stat(filepath.Dir(filepath.Dir(kept))); !os.IsNotExist(err) {
				t.Fatalf("the unpacked copy stayed: %v", err)
			}
			if _, err := os.Stat(other); err != nil {
				t.Fatalf("another download's copy went too: %v", err)
			}
		})
	}
}
