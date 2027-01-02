package sources

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// searchingGone is the reason a Slot carries while a hand search for a copy
// gone from disk runs; SweepSearching reads it after a restart.
const searchingGone = "searching by hand: its file is gone from disk"

// searchingDamaged is the reason a Slot carries while a search for a copy
// reported damaged runs, for SweepSearching too.
const searchingDamaged = "searching: its file was reported damaged"

// cutOffWhy is why a Slot goes back In library when its search was cut off,
// "" when it was not there before.
func cutOffWhy(sl mediafiles.Slot) string {
	switch {
	case sl.LastReason == nil:
	case *sl.LastReason == searchingGone:
		return "a search was cut off; its file is still gone from disk"
	case *sl.LastReason == searchingDamaged:
		return "a search was cut off; its damaged file is still in place"
	}
	return ""
}

// copyToReplace says why a search may look for another copy of a Slot that is
// In library ("": it may not), and whether the copy is protected. One gone from
// disk is for a person's search only. One reported damaged is also looked for
// after the download that was to replace it was refused.
func (s *Searcher) copyToReplace(ctx context.Context, sl mediafiles.Slot, byHand bool) (why string, protected bool) {
	gone, protected := s.copyGone(ctx, sl)
	switch {
	case gone && byHand:
		return searchingGone, protected
	case mediafiles.SlotDamaged(ctx, s.Store.Read(), sl.ID):
		return searchingDamaged, protected
	}
	return "", protected
}

// holdsDamaged says an episode that is In library still looks for a copy: the one
// it has was reported damaged, as one file of two episodes is for both.
func holdsDamaged(e *epSlot) bool {
	return e.sl.State == mediafiles.SlotInLibrary && e.cur != nil && e.cur.Damaged
}

// copyGone reports whether the Slot's File is marked missing from disk, and
// whether that copy is protected.
func (s *Searcher) copyGone(ctx context.Context, sl mediafiles.Slot) (gone, protected bool) {
	if sl.FileID == nil {
		return false, false
	}
	var f mediafiles.File
	if err := mediafiles.LoadFile(ctx, s.Store.Read(), *sl.FileID, &f); err != nil {
		return false, false
	}
	return f.State == "missing", f.Protected
}

// goneToFill reports whether a person's search for a season or an album may
// fill the Slot anew: its File is gone from disk and is not protected.
func (s *Searcher) goneToFill(ctx context.Context, sl mediafiles.Slot) bool {
	if sl.State != mediafiles.SlotInLibrary {
		return false
	}
	gone, protected := s.copyGone(ctx, sl)
	return gone && !protected
}

// searchingWhy is the reason for moving a Slot to searching: searchingGone
// for one In library, so a search cut off puts it back there.
func searchingWhy(sl mediafiles.Slot, why string) string {
	if sl.State == mediafiles.SlotInLibrary {
		return searchingGone
	}
	return why
}
