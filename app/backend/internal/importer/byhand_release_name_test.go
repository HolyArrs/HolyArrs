package importer

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// #1841: a loosely named file imported by hand from a grabbed download
// keeps the grabbed release's name, so it is judged and named by it.
func TestByHandImportKeepsGrabbedReleaseName(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		release    bool
	}{
		{"grabbed", "Dune.Part.Two.2024.UHD.BluRay.2160p.DDP.7.1.x265-GRP", true},
		{"no release", "Dune Part Two", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := setup(t)
			ctx := context.Background()
			const rel = "Dune.Part.Two.2024.UHD.BluRay.2160p.DDP.7.1.x265-GRP"
			setFilesSeen(t, w, rel+"/Dune Part Two.mkv")
			if tc.release {
				sentByHolyArrs(t, w)
			}
			if err := w.s.Write(ctx, func(tx *sql.Tx) error {
				if _, err := tx.Exec("UPDATE slots SET state = ? WHERE id = ?", mediafiles.SlotNeedsADecision, w.slotID); err != nil {
					return err
				}
				if !tc.release {
					_, err := tx.Exec("UPDATE downloads SET release_id = NULL WHERE id = ?", w.dlID)
					return err
				}
				_, err := tx.Exec("UPDATE releases SET name = ? WHERE id = (SELECT release_id FROM downloads WHERE id = ?)", rel, w.dlID)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			im := &Importer{Store: w.s}
			r, err := im.ImportReviewFile(ctx, w.slotID, w.dlID, false, domain.System)
			if err != nil || r.Outcome != "placed" {
				t.Fatalf("review import %+v %v", r, err)
			}
			sl := slot308(t, w)
			var f mediafiles.File
			if sl.FileID == nil || database.Get(ctx, w.s.Read(), "files", *sl.FileID, &f) != nil {
				t.Fatalf("slot %+v", sl)
			}
			if f.ReleaseName == nil || *f.ReleaseName != tc.want {
				t.Fatalf("release name %q, want %q (placed %s)", *f.ReleaseName, tc.want, r.Target)
			}
		})
	}
}
