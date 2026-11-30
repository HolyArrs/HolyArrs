package importer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// #744: a torrent whose video an earlier import found here and that is now
// gone (moved or deleted outside HolyArrs) is let go and the movie stays
// wanted, instead of waiting in Needs a decision for ever.
func TestTorrentSeenThenGoneIsLetGo(t *testing.T) {
	w := setup(t)
	if err := execSQL(w.s, "UPDATE slots SET active_download_id = ? WHERE id = ?", w.dlID, w.slotID); err != nil {
		t.Fatal(err)
	}
	gone := 0
	im := &Importer{Store: w.s, OnFilesGone: func(context.Context, int64) { gone++ }}
	dry, err := im.Import(context.Background(), w.dlID, true, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := json.Marshal(dry.Plan)
	if err := execSQL(w.s, `INSERT INTO imports (download_id, state, plan, from_path, kind, mode, created_at, created_by, updated_at, updated_by)
		VALUES (?, 'failed', ?, ?, 'movie', 'auto', '2026-11-30T00:00:00Z', '{}', '2026-11-30T00:00:00Z', '{}')`, w.dlID, string(plan), w.dl); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(w.dl, relName+".mkv")); err != nil {
		t.Fatal(err)
	}
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	var sl mediafiles.Slot
	if err := database.Get(context.Background(), w.s.Read(), "slots", w.slotID, &sl); err != nil {
		t.Fatal(err)
	}
	if gone != 1 || sl.State != mediafiles.SlotWanted || sl.LastReason == nil || *sl.LastReason != FilesGoneReason {
		t.Fatalf("slot %s reason %v, gone %d", sl.State, ptrText(sl.LastReason), gone)
	}
}

// A prior import that did not find the file (a seedbox still syncing, #819)
// is no proof it was here: the torrent keeps waiting.
func TestTorrentNeverSeenKeepsWaiting(t *testing.T) {
	plan := []mediafiles.PlanStep{{SourceFile: "/dl/a.mkv", Method: "hardlink"}}
	w := setup(t)
	steps, _ := json.Marshal([]mediafiles.PlanStep{{SourceFile: "/dl/a.mkv", Method: "refuse", Why: []string{notInFolderWhy}}})
	if err := execSQL(w.s, `INSERT INTO imports (download_id, state, plan, from_path, kind, mode, created_at, created_by, updated_at, updated_by)
		VALUES (?, 'failed', ?, '/dl', 'movie', 'auto', '2026-11-30T00:00:00Z', '{}', '2026-11-30T00:00:00Z', '{}')`, w.dlID, string(steps)); err != nil {
		t.Fatal(err)
	}
	if seenHere(context.Background(), w.s.Read(), w.dlID, plan) {
		t.Fatal("a file never found here counted as seen")
	}
	if seenHere(context.Background(), w.s.Read(), w.dlID+99, plan) {
		t.Fatal("no prior import counted as seen")
	}
}
