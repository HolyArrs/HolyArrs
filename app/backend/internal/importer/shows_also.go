package importer

import (
	"context"
	"maps"
	"slices"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// showJoin is a show import about to be planned. A release a person picked may
// hold more than the episodes it was picked for (a pack picked from one
// episode, a torrent that grew), so the other missing episodes its files name
// join the download first and are imported with it.
type showJoin struct {
	d             *domain.Download
	dr            domain.Downloader
	t             *ShowTarget
	root          string
	cands         []Candidate
	ver           mediafiles.Version
	ti            mediafiles.Title
	items         []mediafiles.Item
	slotOf        map[int64]int64
	slots         map[int64]*showSlot
	early, dryRun bool
	by            domain.Actor
}

// mayJoin says other episodes may join this download: a person picked its
// release, it is whole, and the show is kept up to date.
func (im *Importer) mayJoin(ctx context.Context, d domain.Download, ti mediafiles.Title, early bool) (bool, error) {
	if early || ti.Kind != "show" || !ti.KeepUpToDate || d.PackFiles != nil || d.ReleaseID == nil {
		return false, nil
	}
	return im.Store.HasEventFor(ctx, "release_chosen_by_hand", *d.ReleaseID)
}

// doneEarly says every episode a download was picked for came in while it was
// still downloading, and others may join now that it is whole.
func (im *Importer) doneEarly(ctx context.Context, d domain.Download, dr domain.Downloader, ti mediafiles.Title) bool {
	_, placed, _ := im.importedEarly(ctx, d, dr)
	may, err := im.mayJoin(ctx, d, ti, false)
	return placed && may && err == nil
}

// planShow plans a show download's files, the joining episodes included.
func (im *Importer) planShow(ctx context.Context, j showJoin) ([]mediafiles.PlanStep, error) {
	t := j.t
	t.videosComing, t.seen = videosComing(*j.d, j.cands, j.early), seenCands(*j.d)
	t.oneVideo = videoFiles(j.cands)+t.videosComing == 1
	may, err := im.mayJoin(ctx, *j.d, j.ti, j.early)
	if err != nil {
		return nil, err
	}
	if may && t.ReleaseName != "" {
		if err := im.join(ctx, j); err != nil {
			return nil, err
		}
	}
	if !j.dryRun && !anyLive(j.slots) {
		return nil, im.noneLive(ctx, *j.d, j.dr, j.early)
	}
	return PlanEpisodes(j.cands, *t), nil
}

// join adds the episodes joining finds to the download, or in a dry run only
// to its plan (what a check plugin and Review see).
func (im *Importer) join(ctx context.Context, j showJoin) error {
	open, err := openSlots(ctx, im.Store.Read(), j)
	if err != nil || len(open) == 0 {
		return err
	}
	more := joining(j, open)
	if len(more) == 0 {
		return nil
	}
	if j.dryRun {
		j.t.Episodes = wantedToo(j, more)
		return nil
	}
	joined, err := im.joinSlots(ctx, *j.d, more, j.by)
	if err != nil || len(joined) == 0 {
		return err
	}
	j.d.SlotIDs = append(slices.Clone(j.d.SlotIDs), joined...)
	now, _, _, err := readShowSlots(ctx, im.Store.Read(), *j.d)
	if err != nil {
		return err
	}
	for _, id := range joined {
		j.slots[id] = now[id]
		im.publish("slot", map[string]any{"id": id, "state": mediafiles.SlotDownloading})
	}
	j.t.Episodes = showEpisodes(j.items, j.slotOf, j.slots, false)
	return nil
}

// joining lists the open Slots a file of the download fills. The files must
// count episodes as the library does: none joins unless a picked episode is
// found by its file's own numbers, not only as what the release was grabbed as.
func joining(j showJoin, open map[int64]bool) []int64 {
	probe := *j.t
	probe.Episodes = wantedToo(j, slices.Collect(maps.Keys(open)))
	sure := false
	var more []int64
	for _, st := range PlanEpisodes(j.cands, probe) {
		if st.Method != "hardlink" || slices.ContainsFunc(st.Why, func(w string) bool { return strings.Contains(w, "(grabbed as ") }) {
			continue
		}
		// A file switched off in the Downloader, or still being copied, does not
		// bring its episode along: that would hold it back from searching.
		there := !sourceNotPresent(j.root, j.cands, st.SourceFile) && !copyInProgress(j.cands, st.SourceFile)
		for _, id := range st.TargetSlotIDs {
			sure = sure || j.slots[id] != nil
			if open[id] && there {
				more = append(more, id)
			}
		}
	}
	if !sure {
		return nil
	}
	slices.Sort(more)
	return more
}

// wantedToo is the show's episodes with the download's own and these Slots wanted.
func wantedToo(j showJoin, ids []int64) []Episode {
	eps := showEpisodes(j.items, j.slotOf, j.slots, true)
	for i := range eps {
		eps[i].Wanted = eps[i].Wanted || slices.Contains(ids, eps[i].SlotID)
	}
	return eps
}

func anyLive(slots map[int64]*showSlot) bool {
	for _, ss := range slots {
		if ss.live {
			return true
		}
	}
	return false
}

// isOpen says a Slot is looking for its episode: no file, no download, and
// not waiting for a release or a person. A search going on finds it busy
// afterwards and picks nothing for it.
func isOpen(sl mediafiles.Slot) bool {
	return (sl.State == mediafiles.SlotWanted || sl.State == mediafiles.SlotSearching) && sl.FileID == nil && sl.ActiveDownloadID == nil
}
