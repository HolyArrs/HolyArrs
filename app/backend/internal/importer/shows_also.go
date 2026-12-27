package importer

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// planShow plans a show download's files. A release a person picked may hold
// more than the episodes it was picked from (a pack picked from one episode,
// a torrent that grew), so the other wanted episodes its files name join the
// download first and are imported with it.
func (im *Importer) planShow(ctx context.Context, d *domain.Download, t *ShowTarget, cands []Candidate, items []mediafiles.Item,
	slotOf map[int64]int64, slots map[int64]*showSlot, early, dryRun bool, by domain.Actor) ([]mediafiles.PlanStep, error) {
	t.videosComing, t.seen = videosComing(*d, cands, early), seenCands(*d)
	t.oneVideo = videoFiles(cands)+t.videosComing == 1
	if !early && !dryRun && d.PackFiles == nil && d.ReleaseID != nil && t.ReleaseName != "" {
		byHand, err := im.Store.HasEventFor(ctx, "release_chosen_by_hand", *d.ReleaseID)
		if err != nil {
			return nil, err
		}
		if byHand {
			if err := im.alsoWanted(ctx, d, t, cands, items, slotOf, slots, by); err != nil {
				return nil, err
			}
		}
	}
	return PlanEpisodes(cands, *t), nil
}

// alsoWanted adds to the download the Slots of its Version that are missing
// their episode, followed, and held by one of its files. A Slot with a file,
// one busy with another download and one the release was turned down for stay
// out, so nothing is ever replaced by this.
func (im *Importer) alsoWanted(ctx context.Context, d *domain.Download, t *ShowTarget, cands []Candidate, items []mediafiles.Item,
	slotOf map[int64]int64, slots map[int64]*showSlot, by domain.Actor) error {
	open, err := openSlots(ctx, im.Store.Read(), *d, items, slotOf)
	if err != nil || len(open) == 0 {
		return err
	}
	probe := *t
	probe.Episodes = showEpisodes(items, slotOf, slots, false)
	for i := range probe.Episodes {
		if open[probe.Episodes[i].SlotID] {
			probe.Episodes[i].Wanted = true
		}
	}
	// The files must count episodes as the library does: one of the episodes
	// picked is found by its file's own numbers, not only as what the release
	// was grabbed as.
	sure := false
	var more []int64
	for _, st := range PlanEpisodes(cands, probe) {
		if st.Method != "hardlink" || slices.ContainsFunc(st.Why, func(w string) bool { return strings.Contains(w, "(grabbed as ") }) {
			continue
		}
		for _, id := range st.TargetSlotIDs {
			switch {
			case slots[id] != nil:
				sure = sure || slots[id].live
			case open[id]:
				more = append(more, id)
			}
		}
	}
	if !sure || len(more) == 0 {
		return nil
	}
	slices.Sort(more)
	var joined []int64
	if err := im.Store.Write(ctx, func(tx *sql.Tx) error {
		joined = nil
		for _, id := range more {
			var sl mediafiles.Slot
			if err := database.Get(ctx, tx, "slots", id, &sl); err != nil {
				return err
			}
			if !emptyWanted(sl) {
				continue
			}
			for _, to := range []mediafiles.SlotState{mediafiles.SlotSearching, mediafiles.SlotChosen, mediafiles.SlotDownloading} {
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
	}); err != nil || len(joined) == 0 {
		return err
	}
	d.SlotIDs = append(slices.Clone(d.SlotIDs), joined...)
	now, _, _, err := readShowSlots(ctx, im.Store.Read(), *d)
	if err != nil {
		return err
	}
	for _, id := range joined {
		slots[id] = now[id]
		im.publish("slot", map[string]any{"id": id, "state": mediafiles.SlotDownloading})
	}
	t.Episodes = showEpisodes(items, slotOf, slots, false)
	return nil
}

// emptyWanted says a Slot is looking for its episode: wanted, with no file
// and no download.
func emptyWanted(sl mediafiles.Slot) bool {
	return sl.State == mediafiles.SlotWanted && sl.FileID == nil && sl.ActiveDownloadID == nil
}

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
