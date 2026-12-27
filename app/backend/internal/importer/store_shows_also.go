package importer

import (
	"context"
	"database/sql"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// openSlots lists the Slots of the download's Version a release may still
// fill besides its own: an episode wanted, followed and without a file.
func openSlots(ctx context.Context, db *sql.DB, d domain.Download, items []mediafiles.Item, slotOf map[int64]int64) (map[int64]bool, error) {
	var rel domain.Release
	if err := database.Get(ctx, db, "releases", *d.ReleaseID, &rel); err != nil {
		return nil, err
	}
	turned, _ := rel.Verdict["turned_down_slot_ids"].([]any)
	if len(turned) == 0 && rel.State == "turned_down" {
		return nil, nil
	}
	var ids []int64
	for _, it := range items {
		if id := slotOf[it.ID]; id != 0 && !slices.Contains(d.SlotIDs, id) && !slices.ContainsFunc(turned, func(x any) bool { n, _ := x.(float64); return int64(n) == id }) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := database.Select[mediafiles.Slot](ctx, db, "slots", "id IN (SELECT value FROM json_each(?))", jsonIDs(ids))
	if err != nil {
		return nil, err
	}
	parts, err := database.Select[mediafiles.Part](ctx, db, "parts", "id IN (SELECT value FROM json_each(?))", jsonIDs(partIDs(items)))
	if err != nil {
		return nil, err
	}
	seasonOff := map[int64]bool{}
	for _, p := range parts {
		seasonOff[p.ID] = !p.KeepUpToDate
	}
	followed := map[int64]bool{}
	for _, it := range items {
		followed[slotOf[it.ID]] = it.Kind == "episode" && it.KeepUpToDate && (it.PartID == nil || !seasonOff[*it.PartID])
	}
	out := map[int64]bool{}
	for _, sl := range rows {
		keep := followed[sl.ID]
		if sl.KeepUpToDate != nil {
			keep = *sl.KeepUpToDate
		}
		if keep && emptyWanted(sl) {
			out[sl.ID] = true
		}
	}
	return out, nil
}

func partIDs(items []mediafiles.Item) []int64 {
	var out []int64
	for _, it := range items {
		if it.PartID != nil && !slices.Contains(out, *it.PartID) {
			out = append(out, *it.PartID)
		}
	}
	return out
}
