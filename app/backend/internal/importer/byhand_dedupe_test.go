package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestImportByHandRefusesSecondFileForSameSlot(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replace bool
	}{
		{name: "without replace", replace: false},
		{name: "with replace", replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := showSetup(t, []int{1}, ep(1))
			if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE slots SET state = 'wanted', chosen_release_id = NULL WHERE id = ?", w.slots[1])
				return err
			}); err != nil {
				t.Fatal(err)
			}
			first := filepath.Join(w.dl, "Copper.Valley.S01E01.1080p.WEB-DL.H264-GRP.mkv")
			second := filepath.Join(w.dl, "Copper.Valley.S01E01.2160p.WEB-DL.H265-GRP.mkv")
			write(t, first, 2048)
			write(t, second, 4096)

			im := &Importer{Store: w.s, SavePath: w.dl}
			rs, err := im.ImportByHand(context.Background(), []ByHandItem{
				{Path: first, SlotID: w.slots[1], Replace: tc.replace},
				{Path: second, SlotID: w.slots[1], Replace: tc.replace},
			}, domain.System)
			if err != nil {
				t.Fatalf("ImportByHand: %v", err)
			}
			if len(rs) != 2 {
				t.Fatalf("got %d results, want 2", len(rs))
			}
			if rs[0].Outcome != "placed" {
				t.Fatalf("first result = %+v, want placed", rs[0])
			}
			if rs[1].Outcome != "refused" {
				t.Fatalf("second result = %+v, want refused", rs[1])
			}
			if rs[1].Error != "another file in this import already went to this item" {
				t.Fatalf("second error = %q, want duplicate-slot refusal", rs[1].Error)
			}
		})
	}
}
