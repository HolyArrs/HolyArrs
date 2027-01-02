package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A file whose short name is part of another special's name fills its own
// number, and the other special's copy stays, also with delete at once on.
func TestImportShortSpecialNameKeepsTheOtherCopy3631(t *testing.T) {
	in := "Copper.Valley.S00E02.Interview.1080p.WEB.H264-HOLYARRS.mkv"
	w := showSetup(t, []int{1, 2}, in)
	ctx := context.Background()
	rules := DefaultFileRules()
	rules.DeleteAtOnce = true
	if err := SaveFileRules(ctx, w.s, rules, domain.System); err != nil {
		t.Fatal(err)
	}
	old := "Copper.Valley.S00E01.720p.HDTV.x264-OLD"
	rel := "Copper Valley (2025)/Specials/" + old + ".mkv"
	write(t, filepath.Join(w.lib, filepath.FromSlash(rel)), 100)
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		for n, name := range []string{"Interview", "Interview with Tom Baker"} {
			if _, err := tx.Exec("UPDATE items SET name = ?, numbers = json_set(numbers, '$.season', 0) WHERE id = (SELECT item_id FROM slots WHERE id = ?)",
				name, w.slots[n+1]); err != nil {
				return err
			}
		}
		f := &mediafiles.File{SlotIDs: []int64{w.slots[1]}, VersionID: w.vID, RelativePath: rel, Size: 100, AddedAt: time.Now().Add(-time.Hour),
			Languages: []string{}, MediaInfo: map[string]any{}, ReleaseName: &old, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
		id, err := database.Insert(tx, "files", f, domain.System)
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE slots SET file_id = ? WHERE id = ?", id, w.slots[1])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(w.lib, filepath.FromSlash(rel))); err != nil {
		t.Fatalf("the other special's copy is gone: %v", err)
	}
	sl := w.slot(t, 2)
	if sl.FileID == nil {
		t.Fatalf("S00E02 not filled: %+v", sl)
	}
}
