package sources

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A Source's picks limit. A Release it holds back waits (a timed hold) until the
// oldest pick in the window is old enough, and the count is read again inside the
// write that chooses a Release, so two searches can't both take the last pick.

// limitRule marks a verdict or hold made for a Source's picks limit.
const limitRule = "source_limit"

// limitWindow is the time the Source's picks are counted over; without one, a day.
func limitWindow(src domain.Source) time.Duration {
	if w := time.Duration(src.Limits.WindowSeconds) * time.Second; w > 0 {
		return w
	}
	return 24 * time.Hour
}

// windowWords writes a window as 24h, 90m or 45s.
func windowWords(d time.Duration) string {
	switch {
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

// sourceFullError says a Source has no pick left until the given time.
type sourceFullError struct {
	why   string
	until time.Time
}

func (e *sourceFullError) Error() string { return e.why }

// sourceFull is the sourceFullError in err, or nil.
func sourceFull(err error) *sourceFullError {
	var full *sourceFullError
	if errors.As(err, &full) {
		return full
	}
	return nil
}

// limitReached reports whether the Source has no pick left, counting picked ones
// not saved yet. A nil error means there is room, or the count could not be read.
func limitReached(ctx context.Context, q database.Querier, src domain.Source, now time.Time, picked int) *sourceFullError {
	limit := src.Limits.GrabsPerWindow
	if limit <= 0 {
		return nil
	}
	window := limitWindow(src)
	since := database.FormatTime(now.Add(-window))
	stored, err := picksSince(ctx, q, src.ID, since)
	n := stored + picked
	if err != nil || n < limit {
		return nil
	}
	// Room comes back when enough of the oldest picks leave the window.
	until := now.Add(window)
	if k := n - limit; k < stored {
		if t, err := pickAt(ctx, q, src.ID, since, k); err == nil {
			until = t.Add(window)
		}
	}
	// A second's margin, so the pick is really out of the window when the wait ends.
	return &sourceFullError{until: until.Add(time.Second).UTC(),
		why: fmt.Sprintf("Indexer %s is at its pick limit: %d of %d in the last %s", src.Name, n, limit, windowWords(window))}
}

// overGrabLimit reports whether the Source has already given its picks for the current window, and says why in plain words. Picks not yet sent to a downloader count too, and so do the picked ones this pass chose and has not saved yet.
func (s *Searcher) overGrabLimit(ctx context.Context, src domain.Source, now time.Time, picked int) (bool, string) {
	if full := limitReached(ctx, s.Store.Read(), src, now, picked); full != nil {
		return true, full.why
	}
	return false, ""
}

// counted reports whether the Release is one of its Source's picks in the window
// already, so another Slot taking the same Release adds none.
func counted(ctx context.Context, q database.Querier, src domain.Source, releaseID int64, now time.Time) bool {
	if releaseID == 0 {
		return false
	}
	yes, err := pickedSince(ctx, q, releaseID, database.FormatTime(now.Add(-limitWindow(src))))
	return err == nil && yes
}

// onlyWaiting reports whether no pick can be sent before its Source has room.
func onlyWaiting(picks []showPick, vs []mediafiles.Verdict) bool {
	return !slices.ContainsFunc(picks, func(p showPick) bool { return limitWhy(vs[p.idx]) == "" })
}

// grabRoomTx refuses to choose a Release whose Source has no pick left, unless
// the Release is counted already.
func grabRoomTx(ctx context.Context, tx *sql.Tx, releaseID int64) error {
	var src domain.Source
	sourceID, err := releaseSource(ctx, tx, releaseID)
	if err != nil || database.Get(ctx, tx, "sources", sourceID, &src) != nil {
		return nil // a Release whose Source is gone has no limit
	}
	now := time.Now().UTC()
	if full := limitReached(ctx, tx, src, now, 0); full != nil && !counted(ctx, tx, src, releaseID, now) {
		return full
	}
	return nil
}

// holdForLimit marks a verdict as waiting for room in its Source's limit. A wait
// it has for another reason comes first: the limit is read again when that ends.
func holdForLimit(v *mediafiles.Verdict, full *sourceFullError, now time.Time) {
	v.Outcome = "held"
	if v.PolicyHold || v.HoldUntil != nil && now.Before(*v.HoldUntil) {
		return
	}
	v.HoldUntil = &full.until
	v.Reasons = append(v.Reasons, mediafiles.Reason{Step: "wait", Rule: limitRule, Effect: "hold", Detail: full.why})
}

// limitWhy is the picks limit a verdict waits for, or "".
func limitWhy(v mediafiles.Verdict) string {
	for _, r := range slices.Backward(v.Reasons) {
		if r.Rule == limitRule && r.Effect == "hold" {
			return r.Detail
		}
	}
	return ""
}

// sayLimit puts the limit as the reason of the Slots held for it.
func (s *Searcher) sayLimit(ctx context.Context, slotIDs []int64, why string, by domain.Actor) error {
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, id := range slotIDs {
			if err := mediafiles.SetSlotReasonTx(tx, id, why, by); err != nil {
				return err
			}
		}
		return nil
	})
}

// holdFull holds a Release that could not be chosen because its Source filled up
// meanwhile, and says so. Any other error comes back unchanged, and a Slot taken
// meanwhile is left alone.
func (s *Searcher) holdFull(ctx context.Context, err error, slotIDs []int64, releaseID int64, name string, by domain.Actor) error {
	full := sourceFull(err)
	if full == nil {
		return err
	}
	if err := s.settleHeldMany(ctx, slotIDs, releaseID, name, full.until, by); err != nil {
		if errors.Is(err, ErrBusy) {
			return nil
		}
		return err
	}
	newWait := false
	reason, _ := json.Marshal(mediafiles.Reason{Step: "wait", Rule: limitRule, Effect: "hold", Detail: full.why})
	if err := s.Store.Write(ctx, func(tx *sql.Tx) (err error) {
		newWait, err = noteLimitWaitTx(ctx, tx, releaseID, string(reason))
		return err
	}); err != nil {
		return err
	}
	if err := s.sayLimit(ctx, slotIDs, full.why, by); err != nil {
		return err
	}
	for _, id := range slotIDs {
		s.publish("slot", map[string]any{"id": id, "state": mediafiles.SlotHeld, "reason": full.why})
	}
	// A Release that waits again, window after window, is said once.
	if newWait && len(slotIDs) > 0 {
		titleID, _ := mediafiles.SlotTitleID(ctx, s.Store.Read(), slotIDs[0])
		for _, id := range slotIDs {
			s.addEvent(ctx, by, nil, titleID, id, EventReleaseHeld, "Holding "+strings.TrimSpace(name), map[string]any{"release_id": releaseID, "reason": full.why})
		}
	}
	return nil
}

// handLimit is why a person's pick of rel goes over its Source's limit, or "".
// The pick needs force then, so the person sees the limit and decides.
func (s *Searcher) handLimit(ctx context.Context, rel domain.Release) string {
	var src domain.Source
	db, now := s.Store.Read(), time.Now().UTC()
	if database.Get(ctx, db, "sources", rel.SourceID, &src) != nil {
		return ""
	}
	if full := limitReached(ctx, db, src, now, 0); full != nil && !counted(ctx, db, src, rel.ID, now) {
		return full.why
	}
	return ""
}

// handRoomTx is handLimit read again inside the write of a pick not forced, for
// a Source that filled up since.
func handRoomTx(ctx context.Context, tx *sql.Tx, releaseID int64, force bool) error {
	if full := sourceFull(grabRoomTx(ctx, tx, releaseID)); full != nil && !force {
		return &NeedsForceError{Reasons: []string{full.why}}
	}
	return nil
}

// limitViews says on every listed Release whose Source has no pick left that
// choosing it goes over the limit, so a person is asked before it is sent. The
// views come back changed; the given ones are not touched.
func limitViews(ctx context.Context, db *sql.DB, vs []ReleaseView, now time.Time) []ReleaseView {
	out := slices.Clone(vs)
	fulls := map[int64]*sourceFullError{}
	for i := range out {
		v := &out[i]
		full, read := fulls[v.SourceID]
		if !read {
			var src domain.Source
			if database.Get(ctx, db, "sources", v.SourceID, &src) == nil {
				full = limitReached(ctx, db, src, now, 0)
			}
			fulls[v.SourceID] = full
		}
		if full == nil || v.State == "chosen" {
			continue
		}
		// In place of what the search said about it then.
		v.Reasons = slices.DeleteFunc(slices.Clone(v.Reasons), func(r Reason) bool { return strings.HasSuffix(r.Code, "."+limitRule) })
		v.Reasons = append(v.Reasons, Reason{Code: "limit." + limitRule, Effect: "fail", Text: full.why})
		v.NeedsForce = true
	}
	return out
}

// limitHoldsWithRoom lists the Slots waiting only for a Source's limit that has
// room before the time worked out for it: the limit was raised or taken off, or
// a pick never left.
func (s *Searcher) limitHoldsWithRoom(ctx context.Context, now time.Time) ([]mediafiles.Slot, error) {
	db := s.Store.Read()
	slots, err := mediafiles.HeldSlotsWaiting(ctx, db, now)
	if err != nil || len(slots) == 0 {
		return nil, err
	}
	of, err := limitHeldSources(ctx, db)
	if err != nil || len(of) == 0 {
		return nil, err
	}
	room := map[int64]bool{}
	var out []mediafiles.Slot
	for _, sl := range slots {
		id, ok := of[*sl.HeldReleaseID]
		if !ok {
			continue
		}
		if _, read := room[id]; !read {
			var src domain.Source
			room[id] = database.Get(ctx, db, "sources", id, &src) == nil && limitReached(ctx, db, src, now, 0) == nil
		}
		if room[id] {
			out = append(out, sl)
		}
	}
	return out, nil
}

// endLimitWaits makes the Slots of limitHoldsWithRoom due now, so grabHeld takes
// them with all its checks.
func (s *Searcher) endLimitWaits(ctx context.Context, now time.Time) error {
	slots, err := s.limitHoldsWithRoom(ctx, now)
	if err != nil || len(slots) == 0 {
		return err
	}
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, sl := range slots {
			if held, err := mediafiles.HeldReleaseOf(ctx, tx, sl.ID); err != nil {
				return err
			} else if held.Valid && held.Int64 == *sl.HeldReleaseID {
				if err := mediafiles.SetSlotHeldTx(tx, sl.ID, held.Int64, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// lookPastLimit puts Slots waiting only for a Source's limit back to looking, for
// the missing search that is about to ask every Source for them: another one may
// have a Release, and with none the search holds the same one again.
func (s *Searcher) lookPastLimit(ctx context.Context, list []missingSlot, by domain.Actor) error {
	if !slices.ContainsFunc(list, func(f missingSlot) bool { return f.held }) {
		return nil
	}
	return s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, f := range list {
			if !f.held {
				continue
			}
			if st, err := slotStateTx(tx, f.id); err != nil || st != mediafiles.SlotHeld {
				continue // chosen, or let go, since it was listed
			}
			if err := passOverHeldTx(tx, f.id, 0, by); err != nil {
				return err
			}
			to := mediafiles.SlotWanted
			if has, err := mediafiles.SlotHasFileTx(tx, f.id); err != nil {
				return err
			} else if has {
				to = mediafiles.SlotBetterWanted
			}
			if err := mediafiles.MoveSlotTx(tx, f.id, to, lookPastWhy, by); err != nil {
				return err
			}
		}
		return nil
	})
}

// lookPastWhy is the reason of a Slot lookPastLimit let go, until its search runs.
const lookPastWhy = "waiting for an indexer's pick limit; asking the other indexers too"
