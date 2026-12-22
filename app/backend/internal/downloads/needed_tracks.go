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
func alsoChosen(ctx context.Context, db database.Querier, rel domain.Release, slotID, versionID, intentID int64) (ids []int64, err error) {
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
		ids = append(ids, id)
	}
	return ids, err
}

// neededTracks lists the tracks a grab of rel for slotID should fill, or nil for
// a movie or show. It is nil too when any track can't be read in full: a partial
// list would leave tracks behind.
func neededTracks(ctx context.Context, db database.Querier, rel domain.Release, slotID int64) []Track {
	var sl mediafiles.Slot
	if database.Get(ctx, db, "slots", slotID, &sl) != nil {
		return nil
	}
	more, err := alsoChosen(ctx, db, rel, slotID, sl.VersionID, 0)
	if err != nil {
		return nil
	}
	ids := append([]int64{slotID}, more...)
	out := make([]Track, 0, len(ids))
	for _, id := range ids {
		var s mediafiles.Slot
		var it mediafiles.Item
		if database.Get(ctx, db, "slots", id, &s) != nil || database.Get(ctx, db, "items", s.ItemID, &it) != nil ||
			it.Kind != "track" || it.Numbers.Track == nil || it.Name == nil || *it.Name == "" {
			return nil
		}
		t := Track{Disc: 1, Number: *it.Numbers.Track, Title: *it.Name}
		if it.Numbers.Disc != nil {
			t.Disc = *it.Numbers.Disc
		}
		out = append(out, t)
	}
	return out
}
