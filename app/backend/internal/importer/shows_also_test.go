package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// pickedByHand is a download a person picked from episode 1's slot, with the
// show's other episodes wanted.
func pickedByHand(t *testing.T, files ...string) showWorld {
	t.Helper()
	w := showSetup(t, []int{1}, files...)
	// What the app records when a person picks a release; the send itself is a
	// system job.
	if err := w.s.AddEvent(context.Background(), &domain.Event{Actor: domain.System, Kind: "release_chosen_by_hand",
		Summary: "Chosen by hand", Data: map[string]any{"release_id": w.relID}}); err != nil {
		t.Fatal(err)
	}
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
		"has a file":      `UPDATE slots SET file_id = (SELECT max(id) FROM files) WHERE id = ?`,
		"dropped":         "UPDATE items SET dropped_at = '2026-01-01T00:00:00Z' WHERE id = (SELECT item_id FROM slots WHERE id = ?)",
		"season not kept": "UPDATE items SET keep_up_to_date = 0 WHERE id = (SELECT item_id FROM slots WHERE id = ?)",
	} {
		t.Run(name, func(t *testing.T) {
			w := pickedByHand(t, ep(1), ep(2), ep(3))
			if name == "has a file" {
				write(t, filepath.Join(w.lib, "other.mkv"), 2048)
				if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
					_, err := database.Insert(tx, "files", &mediafiles.File{VersionID: w.vID, RelativePath: "other.mkv", SlotIDs: []int64{w.slots[2]}, State: "present", Origin: "found", PlacedBy: "copy", Role: "main"}, domain.System)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			alsoExec(t, w, change, w.slots[2])
			ids := alsoImport(t, w)
			if slices.Contains(ids, w.slots[2]) || !slices.Contains(ids, w.slots[3]) {
				t.Fatalf("slot_ids %v", ids)
			}
			if sl := w.slot(t, 2); sl.ActiveDownloadID != nil || name != "has a file" && sl.FileID != nil {
				t.Fatalf("E02 was filled: %+v", sl)
			}
		})
	}
}

// A slot another download is filling stays with it.
func TestAlsoWantedLeavesABusySlot(t *testing.T) {
	w := pickedByHand(t, ep(1), ep(2))
	alsoExec(t, w, `INSERT INTO downloads (downloader_id, external_id, slot_ids, state, progress, files_seen, save_path, started_by, created_at, created_by, updated_at, updated_by)
		SELECT downloader_id, 'other', json_array(?), 'downloading', 0, '[]', save_path, started_by, created_at, created_by, updated_at, updated_by FROM downloads`, w.slots[2])
	alsoExec(t, w, "UPDATE slots SET active_download_id = (SELECT max(id) FROM downloads) WHERE id = ?", w.slots[2])
	if ids := alsoImport(t, w); len(ids) != 1 || w.slot(t, 2).FileID != nil {
		t.Fatalf("slot_ids %v", ids)
	}
}

// The plugin that checks a download's files sees the joining ones too.
func TestAlsoWantedIsCheckedBeforeImport(t *testing.T) {
	w := pickedByHand(t, ep(1), ep(2), ep(3))
	files, _ := (&Importer{Store: w.s}).importable(context.Background(), w.dlID, []int64{w.slots[1]}, domain.System)
	if len(files) != 3 || w.slot(t, 2).State != mediafiles.SlotWanted {
		t.Fatalf("files %v", files)
	}
}

// A file that is not on disk (unticked in the Downloader) holds nothing back.
func TestAlsoWantedSkipsAFileNotThere(t *testing.T) {
	w := pickedByHand(t, ep(1), ep(2), ep(3))
	if err := os.Remove(filepath.Join(w.dl, packName, ep(2))); err != nil {
		t.Fatal(err)
	}
	if ids := alsoImport(t, w); slices.Contains(ids, w.slots[2]) || !slices.Contains(ids, w.slots[3]) || w.slot(t, 2).State != mediafiles.SlotWanted {
		t.Fatalf("slot_ids %v", ids)
	}
}

func TestAlsoWantedNeedsAFollowedShowAndVersion(t *testing.T) {
	for _, q := range []string{"UPDATE titles SET keep_up_to_date = 0", "UPDATE versions SET keep_up_to_date = 0"} {
		w := pickedByHand(t, ep(1), ep(2))
		alsoExec(t, w, q)
		if ids := alsoImport(t, w); len(ids) != 1 {
			t.Fatalf("%s: slot_ids %v", q, ids)
		}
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
