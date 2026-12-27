package importer

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// pickedByHand is a download a person picked from episode 1's slot, with the
// show's other episodes wanted.
func pickedByHand(t *testing.T, files ...string) showWorld {
	t.Helper()
	w := showSetup(t, []int{1}, files...)
	alsoExec(t, w, `UPDATE downloads SET started_by = '{"kind":"user","id":1}'`)
	return w
}

func alsoExec(t *testing.T, w showWorld, q string, args ...any) {
	t.Helper()
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func alsoImport(t *testing.T, w showWorld) []int64 {
	t.Helper()
	if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	var d domain.Download
	ids := []int64{}
	rows, err := w.s.Read().Query("SELECT value FROM downloads, json_each(slot_ids) WHERE downloads.id = ?", w.dlID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := rows.Scan(&d.ID); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	return ids
}

func TestAlsoWantedPackPickedFromOneEpisode(t *testing.T) {
	w := pickedByHand(t, ep(1), ep(2), ep(3), ep(4))
	ids := alsoImport(t, w)
	if len(ids) != 4 {
		t.Fatalf("slot_ids %v", ids)
	}
	for n := 1; n <= 4; n++ {
		if sl := w.slot(t, n); sl.FileID == nil || sl.ActiveDownloadID != nil {
			t.Errorf("E%d %+v", n, sl)
		}
	}
}

func TestAlsoWantedLeavesOthersAlone(t *testing.T) {
	for name, change := range map[string]string{
		"not followed":    "UPDATE slots SET keep_up_to_date = 0 WHERE id = ?",
		"not wanted":      "UPDATE slots SET state = 'not_out_yet' WHERE id = ?",
		"turned down":     `UPDATE releases SET verdict = json_object('turned_down_slot_ids', json_array(?))`,
		"another's":       "UPDATE slots SET active_download_id = 999 WHERE id = ?",
		"dropped":         "UPDATE items SET dropped_at = '2026-01-01T00:00:00Z' WHERE id = (SELECT item_id FROM slots WHERE id = ?)",
		"season not kept": "UPDATE items SET keep_up_to_date = 0 WHERE id = (SELECT item_id FROM slots WHERE id = ?)",
	} {
		t.Run(name, func(t *testing.T) {
			w := pickedByHand(t, ep(1), ep(2), ep(3))
			alsoExec(t, w, change, w.slots[2])
			ids := alsoImport(t, w)
			if slices.Contains(ids, w.slots[2]) || !slices.Contains(ids, w.slots[3]) {
				t.Fatalf("slot_ids %v", ids)
			}
			if sl := w.slot(t, 2); sl.FileID != nil {
				t.Fatalf("E02 was filled: %+v", sl)
			}
		})
	}
}

func TestAlsoWantedKeepsTheCopyInPlace(t *testing.T) {
	w := pickedByHand(t, ep(1), ep(2))
	alsoImport(t, w)
	first := *w.slot(t, 2).FileID
	// The same files again, picked for E01 once more: E02 has a copy now.
	alsoExec(t, w, "UPDATE slots SET state = 'downloading', file_id = NULL, active_download_id = ? WHERE id = ?", w.dlID, w.slots[1])
	alsoExec(t, w, "UPDATE downloads SET slot_ids = json_array(?), state = 'finished'", w.slots[1])
	alsoExec(t, w, "DELETE FROM imports")
	ids := alsoImport(t, w)
	if slices.Contains(ids, w.slots[2]) || *w.slot(t, 2).FileID != first {
		t.Fatalf("slot_ids %v", ids)
	}
}

func TestAlsoWantedOnlyForAPersonsPick(t *testing.T) {
	w := showSetup(t, []int{1}, ep(1), ep(2))
	if ids := alsoImport(t, w); len(ids) != 1 || w.slot(t, 2).State != mediafiles.SlotWanted {
		t.Fatalf("slot_ids %v", ids)
	}
}

// Nothing joins when no file is the picked episode by its own numbers.
func TestAlsoWantedNeedsThePickedEpisode(t *testing.T) {
	w := pickedByHand(t, ep(2), ep(3))
	ids := alsoImport(t, w)
	if len(ids) != 1 || w.slot(t, 2).FileID != nil || w.slot(t, 3).FileID != nil {
		t.Fatalf("slot_ids %v", ids)
	}
}

// Another Version of the show (4K beside HD) is not filled by this download.
func TestAlsoWantedStaysInItsVersion(t *testing.T) {
	w := pickedByHand(t, ep(1), ep(2))
	alsoExec(t, w, `INSERT INTO versions (title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, keep_up_to_date, created_at, created_by, updated_at, updated_by)
		SELECT title_id, '4K', pick_rules_id, library_folder_id, folder_name || ' 4K', 0, 1, created_at, created_by, updated_at, updated_by FROM versions`)
	alsoExec(t, w, `INSERT INTO slots (item_id, version_id, state, created_at, created_by, updated_at, updated_by)
		SELECT item_id, (SELECT max(id) FROM versions), 'wanted', created_at, created_by, updated_at, updated_by FROM slots`)
	ids := alsoImport(t, w)
	if len(ids) != 2 || !slices.Contains(ids, w.slots[2]) {
		t.Fatalf("slot_ids %v", ids)
	}
}
