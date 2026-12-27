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
func (im *Importer) planShow(ctx context.Context, d *domain.Download, t *ShowTarget, root string, cands []Candidate,
	ver mediafiles.Version, ti mediafiles.Title, items []mediafiles.Item, slotOf map[int64]int64, slots map[int64]*showSlot, early, dryRun bool, by domain.Actor) ([]mediafiles.PlanStep, error) {
	t.videosComing, t.seen = videosComing(*d, cands, early), seenCands(*d)
	t.oneVideo = videoFiles(cands)+t.videosComing == 1
	if !early && ti.KeepUpToDate && d.PackFiles == nil && d.ReleaseID != nil && t.ReleaseName != "" {
		byHand, err := im.Store.HasEventFor(ctx, "release_chosen_by_hand", *d.ReleaseID)
		if err != nil {
			return nil, err
		}
		if byHand {
			if err := im.alsoWanted(ctx, d, t, root, cands, ver, items, slotOf, slots, dryRun, by); err != nil {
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
func (im *Importer) alsoWanted(ctx context.Context, d *domain.Download, t *ShowTarget, root string, cands []Candidate, ver mediafiles.Version,
	items []mediafiles.Item, slotOf map[int64]int64, slots map[int64]*showSlot, dryRun bool, by domain.Actor) error {
	open, err := openSlots(ctx, im.Store.Read(), *d, ver, items, slotOf)
	if err != nil || len(open) == 0 {
		return err
	}
	probe := *t
	probe.Episodes = showEpisodes(items, slotOf, slots, dryRun)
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
		// A file not switched on in the Downloader, or still being copied, does
		// not bring its episode along: it would hold it back from searching.
		if st.Method != "hardlink" || sourceNotPresent(root, cands, st.SourceFile) || copyInProgress(cands, st.SourceFile) || slices.ContainsFunc(st.Why, func(w string) bool { return strings.Contains(w, "(grabbed as ") }) {
			continue
		}
		for _, id := range st.TargetSlotIDs {
			switch {
			case slots[id] != nil:
				sure = sure || dryRun || slots[id].live
			case open[id]:
				more = append(more, id)
			}
		}
	}
	if !sure || len(more) == 0 {
		return nil
	}
	slices.Sort(more)
	if dryRun {
		// The plan a check plugin and Review see holds them too; nothing is written.
		for i := range probe.Episodes {
			if !slices.Contains(more, probe.Episodes[i].SlotID) && slots[probe.Episodes[i].SlotID] == nil {
				probe.Episodes[i].Wanted = false
			}
		}
		t.Episodes = probe.Episodes
		return nil
	}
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

// allEmptyWanted says every one of these Slots is still looking for its
// episode, with no download of its own.
func (im *Importer) allEmptyWanted(ctx context.Context, ids []int64) bool {
	for _, id := range ids {
		var sl mediafiles.Slot
		if database.Get(ctx, im.Store.Read(), "slots", id, &sl) != nil || !emptyWanted(sl) {
			return false
		}
	}
	return true
}
