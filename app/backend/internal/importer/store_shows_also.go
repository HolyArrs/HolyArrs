package importer

import (
	"context"
	"database/sql"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// openSlots lists the Slots of the download's Version that may join it: open
// (isOpen), kept up to date, and not one the release was turned down for. A
// Slot with a file never does, so nothing is ever replaced by joining.
func openSlots(ctx context.Context, db *sql.DB, j showJoin) (map[int64]bool, error) {
	var rel domain.Release
	if err := database.Get(ctx, db, "releases", *j.d.ReleaseID, &rel); err != nil {
		return nil, err
	}
	turned, _ := rel.Verdict["turned_down_slot_ids"].([]any)
	if len(turned) == 0 && rel.State == "turned_down" {
		return nil, nil
	}
	seasons, err := database.Select[mediafiles.Part](ctx, db, "parts", "title_id = ?", j.ti.ID)
	if err != nil {
		return nil, err
	}
	seasonOff := map[int64]bool{}
	for _, p := range seasons {
		seasonOff[p.ID] = !p.KeepUpToDate
	}
	kept := map[int64]bool{}
	for _, it := range j.items {
		kept[it.ID] = it.KeepUpToDate && (it.PartID == nil || !seasonOff[*it.PartID])
	}
	slots, err := database.Select[mediafiles.Slot](ctx, db, "slots", "version_id = ?", j.ver.ID)
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, sl := range slots {
		down := slices.ContainsFunc(turned, func(x any) bool { n, _ := x.(float64); return int64(n) == sl.ID })
		if j.slotOf[sl.ItemID] == sl.ID && j.slots[sl.ID] == nil && isOpen(sl) && !down && mediafiles.SlotKept(sl, kept[sl.ItemID], j.ver.KeepUpToDate) {
			out[sl.ID] = true
		}
	}
	return out, nil
}

// joinSlots gives these Slots to the download in one write, each only if it is
// still open, and returns the ones that joined.
func (im *Importer) joinSlots(ctx context.Context, d domain.Download, ids []int64, by domain.Actor) (joined []int64, err error) {
	err = im.Store.Write(ctx, func(tx *sql.Tx) error {
		joined = nil
		for _, id := range ids {
			var sl mediafiles.Slot
			if err := database.Get(ctx, tx, "slots", id, &sl); err != nil {
				return err
			}
			if !isOpen(sl) {
				continue
			}
			for _, to := range []mediafiles.SlotState{mediafiles.SlotSearching, mediafiles.SlotChosen, mediafiles.SlotDownloading} {
				if to == sl.State {
					continue
				}
				if err := mediafiles.MoveSlotTx(tx, id, to, "the download also holds this episode", by); err != nil {
					return err
				}
			}
			if err := database.Get(ctx, tx, "slots", id, &sl); err != nil {
				return err
			}
			sl.ChosenReleaseID, sl.ActiveDownloadID = d.ReleaseID, &d.ID
			if err := database.Update(tx, "slots", &sl, by); err != nil {
				return err
			}
			joined = append(joined, id)
		}
		if len(joined) == 0 {
			return nil
		}
		var cur domain.Download
		if err := database.Get(ctx, tx, "downloads", d.ID, &cur); err != nil {
			return err
		}
		cur.SlotIDs = append(cur.SlotIDs, joined...)
		return database.Update(tx, "downloads", &cur, by)
	})
	return joined, err
}

// allOpen says every one of these Slots is still looking for its episode.
func (im *Importer) allOpen(ctx context.Context, ids []int64) bool {
	for _, id := range ids {
		var sl mediafiles.Slot
		if database.Get(ctx, im.Store.Read(), "slots", id, &sl) != nil || !isOpen(sl) {
			return false
		}
	}
	return true
}
