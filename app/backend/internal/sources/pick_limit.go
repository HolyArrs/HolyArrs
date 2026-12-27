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
		var at string
		if q.QueryRowContext(ctx, "SELECT at FROM ("+picksSQL+") ORDER BY at LIMIT 1 OFFSET ?",
			src.ID, since, src.ID, since, src.ID, since, k).Scan(&at) == nil {
			if t, err := time.Parse(database.TimeLayout, at); err == nil {
				until = t.Add(window)
			}
		}
	}
	// A second's margin, so the pick is really out of the window when the wait ends.
	return &sourceFullError{until: until.Add(time.Second).UTC(),
		why: fmt.Sprintf("Source %s already gave %d picks in the last %s (its limit)", src.Name, n, windowWords(window))}
}

// overGrabLimit reports whether the Source has already given its picks for the current window, and says why in plain words. Picks not yet sent to a downloader count too, and so do the picked ones this pass chose and has not saved yet.
func (s *Searcher) overGrabLimit(ctx context.Context, src domain.Source, now time.Time, picked int) (bool, string) {
	if full := limitReached(ctx, s.Store.Read(), src, now, picked); full != nil {
		return true, full.why
	}
	return false, ""
}

// chosenAlready reports whether this Source's Release of that name is chosen
// within the window, so another Slot taking it adds no pick.
func (s *Searcher) chosenAlready(ctx context.Context, src domain.Source, name string, now time.Time) bool {
	var yes bool
	err := s.Store.Read().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM releases WHERE source_id = ? AND name = ? AND state = 'chosen' AND updated_at > ?)",
		src.ID, name, database.FormatTime(now.Add(-limitWindow(src)))).Scan(&yes)
	return err == nil && yes
}

// onlyWaiting reports whether no pick can be sent before its Source has room.
func onlyWaiting(picks []showPick, vs []mediafiles.Verdict) bool {
	return !slices.ContainsFunc(picks, func(p showPick) bool { return limitWhy(vs[p.idx]) == "" })
}

// grabRoomTx refuses to choose a Release whose Source has no pick left, unless
// the Release is counted already: chosen, or downloaded within the window.
func grabRoomTx(ctx context.Context, tx *sql.Tx, releaseID int64) error {
	var sourceID int64
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT source_id, state FROM releases WHERE id = ?", releaseID).Scan(&sourceID, &state); err != nil || state == "chosen" {
		return nil // a Release with no Source has no limit
	}
	var src domain.Source
	if err := database.Get(ctx, tx, "sources", sourceID, &src); err != nil {
		return nil
	}
	now := time.Now().UTC()
	var counted bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM downloads WHERE release_id = ? AND created_at > ?)",
		releaseID, database.FormatTime(now.Add(-limitWindow(src)))).Scan(&counted); err != nil || counted {
		return err
	}
	if full := limitReached(ctx, tx, src, now, 0); full != nil {
		return full
	}
	return nil
}

// holdForLimit marks a verdict as waiting for room in its Source's limit. A
// longer wait it already has stays, and a release policy's hold stays a policy hold.
func holdForLimit(v *mediafiles.Verdict, full *sourceFullError) {
	v.Outcome = "held"
	if !v.PolicyHold && (v.HoldUntil == nil || v.HoldUntil.Before(full.until)) {
		until := full.until
		v.HoldUntil = &until
	}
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
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE releases SET verdict = json_insert(json_set(verdict, '$.reasons', coalesce(json_extract(verdict, '$.reasons'), json('[]'))), '$.reasons[#]', json(?))
			WHERE id = ? AND NOT EXISTS (SELECT 1 FROM json_each(verdict, '$.reasons') WHERE json_extract(value, '$.rule') = ?)`, string(reason), releaseID, limitRule)
		if err == nil {
			n, _ := res.RowsAffected()
			newWait = n > 0
		}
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
	if rel.State == "chosen" || database.Get(ctx, s.Store.Read(), "sources", rel.SourceID, &src) != nil {
		return ""
	}
	_, why := s.overGrabLimit(ctx, src, time.Now().UTC(), 0)
	return why
}
