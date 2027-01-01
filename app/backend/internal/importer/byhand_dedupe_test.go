package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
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

// With a 4K Version beside the main one, each file is guessed onto the Version
// whose Quality Rules allow it.
func TestScanByHandGuessesTheVersionByQuality(t *testing.T) {
	w := showSetup(t, []int{1}, ep(1))
	loose := filepath.Join(w.dl, "loose")
	hd := filepath.Join(loose, "Copper.Valley.S01E01.1080p.WEB-DL.H264-GRP.mkv")
	uhd := filepath.Join(loose, "Copper.Valley.S01E01.2160p.WEB-DL.H265-GRP.mkv")
	write(t, hd, 2048)
	write(t, uhd, 4096)
	im := &Importer{Store: w.s, SavePath: w.dl}
	scan := func() (int64, int64) {
		t.Helper()
		sc, err := im.ScanByHand(context.Background(), loose)
		if err != nil || len(sc.Files) != 2 {
			t.Fatalf("scan: %+v, %v", sc, err)
		}
		return sc.Files[0].Guess.VersionID, sc.Files[1].Guess.VersionID
	}
	main, same := scan()
	if main != same {
		t.Fatalf("one Version: %d and %d", main, same)
	}
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		var ruleID int64
		if err := tx.QueryRow("SELECT pick_rules_id FROM versions").Scan(&ruleID); err != nil {
			return err
		}
		var p mediafiles.PickRules
		if err := database.Get(context.Background(), tx, "pick_rules", ruleID, &p); err != nil {
			return err
		}
		p.Body = mediafiles.GoodEveryday()
		if err := database.Update(tx, "pick_rules", &p, domain.System); err != nil {
			return err
		}
		p.ID, p.Name, p.Body = 0, "4K test", mediafiles.FourK()
		if _, err := database.Insert(tx, "pick_rules", &p, domain.System); err != nil {
			return err
		}
		for _, q := range []string{
			`INSERT INTO versions (title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, created_at, created_by, updated_at, updated_by)
				SELECT title_id, '4K', (SELECT max(id) FROM pick_rules), library_folder_id, folder_name || ' 4K', 0, created_at, created_by, updated_at, updated_by FROM versions`,
			`INSERT INTO slots (item_id, version_id, state, created_at, created_by, updated_at, updated_by)
				SELECT item_id, (SELECT max(id) FROM versions), 'wanted', created_at, created_by, updated_at, updated_by FROM slots`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	gotHD, got4K := scan()
	if gotHD != main || got4K == main {
		t.Fatalf("1080p on %d, 2160p on %d, main %d", gotHD, got4K, main)
	}
}
