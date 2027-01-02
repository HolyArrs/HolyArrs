package importer

import (
	"context"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// An episode with no number has nothing to name a file by, so none is placed.
func TestImportByHandRefusesAnEpisodeWithoutANumber(t *testing.T) {
	w, drop := showSetup(t, nil), t.TempDir()
	ctx := context.Background()
	p := filepath.Join(drop, ep(1))
	write(t, p, 2048)
	execAll(t, w.s, []any{"UPDATE items SET numbers = json_set(numbers, '$.episode', -id) WHERE id = (SELECT item_id FROM slots WHERE id = ?)", w.slots[1]})
	if _, err := SaveWatchFolders(ctx, w.s, []string{drop}, domain.System); err != nil {
		t.Fatal(err)
	}
	res, err := (&Importer{Store: w.s}).ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[1]}}, domain.System)
	if err != nil || len(res) != 1 || res[0].Outcome != "refused" || w.slot(t, 1).FileID != nil {
		t.Fatalf("%+v %v", res, err)
	}
}
