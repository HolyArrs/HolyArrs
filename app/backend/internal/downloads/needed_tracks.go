package downloads

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// Track is one album track a grab should fill.
type Track struct {
	Disc   int    `json:"disc"`
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// alsoChosen lists the other Slots one Download of rel fills besides slotID: those
// on its pick list still chosen for it, in the same Version. An old pick list can
// name a Slot chosen since for another Release, and one Download never fills two
// Versions (the feed check may choose one Release for both). With an intent, only
// the Slots it covered count, even when SQLite has reused a Slot's numeric id.
// A Slot that could not be read is left out, and err says so.
func alsoChosen(ctx context.Context, db database.Querier, rel domain.Release, slotID, versionID, intentID int64) (slots []mediafiles.Slot, err error) {
	many := sources.PickSlots(rel)
	if !slices.Contains(many, slotID) {
		return nil, nil
	}
	for _, id := range many {
		if id == slotID {
			continue
		}
		var s mediafiles.Slot
		getErr := database.Get(ctx, db, "slots", id, &s)
		if errors.Is(getErr, database.ErrNotFound) {
			continue
		}
		if getErr != nil {
			err = errors.Join(err, getErr)
			continue
		}
		if s.State != mediafiles.SlotChosen || s.ChosenReleaseID == nil || *s.ChosenReleaseID != rel.ID || s.VersionID != versionID {
			continue
		}
		if intentID != 0 {
			created, covErr := attemptSlotCreated(ctx, db, intentID, id)
			if covErr != nil && !errors.Is(covErr, sql.ErrNoRows) {
				err = errors.Join(err, covErr)
			}
			if covErr != nil || !mediafiles.ChosenForRelease(ctx, db, id, rel.ID, created) {
				continue
			}
		}
		slots = append(slots, s)
	}
	return slots, err
}

type trackSelection struct {
	slots   map[int64]mediafiles.Slot
	partial bool
}

// A Slot may have changed or its ID may have been reused while the plugin answered.
func (sel trackSelection) includes(s mediafiles.Slot) bool {
	if sel.slots == nil {
		return true
	}
	old, ok := sel.slots[s.ID]
	return ok && old.ItemID == s.ItemID && old.CreatedAt.Equal(s.CreatedAt)
}

// neededTracks reads the album and the chosen Slots in one snapshot. Leave the
// list out for a movie, a show or any unreadable track so none are left behind.
func (m *Manager) neededTracks(ctx context.Context, rel domain.Release, slotID int64, req *AddRequest, sel *trackSelection) {
	ctx, closeRead, err := m.Store.BeginRead(ctx)
	if err != nil {
		return
	}
	defer closeRead()
	db := m.Store.Reader(ctx)
	var sl mediafiles.Slot
	if mediafiles.LoadSlot(ctx, db, slotID, &sl) != nil {
		return
	}
	_, album, ok, tracksOK := mediafiles.AlbumTracksOf(ctx, db, sl.ItemID)
	if !ok || !tracksOK || len(album) == 0 {
		return
	}
	more, err := alsoChosen(ctx, db, rel, slotID, sl.VersionID, 0)
	if err != nil {
		return
	}
	items := make(map[int64]mediafiles.Item, len(album))
	for _, it := range album {
		items[it.ID] = it
	}
	slots := make(map[int64]mediafiles.Slot, 1+len(more))
	out := make([]Track, 0, 1+len(more))
	for _, s := range append([]mediafiles.Slot{sl}, more...) {
		it := items[s.ItemID]
		if it.Numbers.Track == nil || it.Name == nil || *it.Name == "" {
			return
		}
		t := Track{Disc: 1, Number: *it.Numbers.Track, Title: *it.Name}
		if it.Numbers.Disc != nil {
			t.Disc = *it.Numbers.Disc
		}
		out = append(out, t)
		slots[s.ID] = s
	}
	sel.slots = slots
	req.Tracks = out
	if len(out) < len(album) {
		req.PartialTracks = &sel.partial
	}
}
