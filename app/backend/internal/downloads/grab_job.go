package downloads

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// HandleGrab runs a grab Job: params release_id, subject the Slot.
func (m *Manager) HandleGrab(ctx context.Context, r *jobs.Run) error {
	if r.Job.Subject == nil || r.Job.Subject.Type != "slot" {
		return errors.New("grab needs a slot subject")
	}
	relID, _ := r.Job.Params["release_id"].(float64)
	by := domain.Actor{Kind: "job", ID: r.Job.ID}
	if r.Job.AskedBy.Kind == "user" {
		// The person who picked it is who the download is for.
		by = r.Job.AskedBy
	}
	if err := m.freeTurnedDown(ctx, int64(relID), r.Job.ID, by); err != nil {
		return err
	}
	// Once more when it is over, for a turn-down that came during the send.
	defer m.letGoTurnedDown(ctx, int64(relID), r.Job.ID, by)
	id, err := m.Grab(ctx, r.Job.Subject.ID, int64(relID), by)
	var sg staleGrab
	if errors.As(err, &sg) {
		// The Slot this Job is named after moved on: a pack is still sent, now named
		// after another Slot it was chosen for and not turned down for meanwhile.
		var rel domain.Release
		getErr := database.Get(ctx, m.Store.Read(), "releases", int64(relID), &rel)
		rest := slices.DeleteFunc(m.alsoChosen(ctx, r.Job.Subject.ID, int64(relID)), func(id int64) bool { return sources.TurnedDownFor(rel, id) })
		if getErr == nil && len(rest) > 0 {
			r.Job.Subject = &domain.Subject{Type: "slot", ID: rest[0]}
			id, err = m.Grab(ctx, rest[0], int64(relID), by)
		}
	}
	if errors.Is(err, errSending) && time.Since(r.Job.CreatedAt) < notArrivedGrace { // later it counts as a failed try
		r.RunAgain(15 * time.Second)
		return nil
	}
	var wait *spaceNotice
	if errors.As(err, &wait) {
		r.SetResult(map[string]any{"space_wait": wait})
		r.RunAgain(30 * time.Second)
		return nil
	}
	var te *TagsError
	if errors.As(err, &te) || errors.Is(err, ErrOutsideTorrent) || errors.Is(err, errPausedRetry) {
		// Retry cannot fix a tag mismatch, an outside torrent or a paused retry.
		if saveErr := m.grabDecision(ctx, r.Job.Subject.ID, int64(relID), err, domain.Actor{Kind: "job", ID: r.Job.ID}); saveErr != nil {
			return saveErr
		}
		r.SetResult(map[string]any{"not_sent": err.Error()})
		return nil
	}
	var nd *NoDownloaderError
	if errors.As(err, &nd) {
		// Nothing can take this protocol. Trying again changes nothing until a person
		// adds a Downloader, so the Slot goes back to wanted at once with the reason,
		// never shown as sent.
		m.giveUp(ctx, r.Job.Subject.ID, int64(relID), nd.Error(), false, domain.Actor{Kind: "job", ID: r.Job.ID})
		r.SetResult(map[string]any{"not_sent": nd.Error()})
		return nil
	}
	if errors.Is(err, mediafiles.ErrLookOnly) {
		// The Slot's Library folder is look-only, so nothing can ever be sent for it.
		// It goes back to wanted at once with that reason, not after the ten-minute
		// sweep with a generic one.
		m.giveUp(ctx, r.Job.Subject.ID, int64(relID), err.Error(), false, domain.Actor{Kind: "job", ID: r.Job.ID})
		r.SetResult(map[string]any{"not_sent": err.Error()})
		return nil
	}
	if errors.As(err, &sg) {
		// The choice this Job was made for was replaced (or its title deleted): the
		// new choice has its own Job, so this one ends without touching the Slot.
		r.SetResult(map[string]any{"not_sent": sg.Error()})
		return nil
	}
	if rr, ok := linkRefused(err); ok {
		// The Release link led to an address HolyArrs may not reach. Another Release
		// from the same Source would likely fail the same way, so the Slot waits for a
		// person with the reason instead of being searched again unseen.
		reason := "not sent: " + rr.msg
		if mediafiles.MoveSlot(ctx, m.Store, r.Job.Subject.ID, mediafiles.SlotNeedsADecision, reason, domain.Actor{Kind: "job", ID: r.Job.ID}) == nil {
			m.publish("slot", map[string]any{"id": r.Job.Subject.ID, "state": mediafiles.SlotNeedsADecision, "reason": reason, "not_sent": true})
			m.notSentEvent(ctx, r.Job.Subject.ID, int64(relID), rr.msg, domain.Actor{Kind: "job", ID: r.Job.ID})
		}
		m.freeOthers(ctx, r.Job.Subject.ID, int64(relID), rr.msg, domain.Actor{Kind: "job", ID: r.Job.ID})
		r.SetResult(map[string]any{"not_sent": rr.msg})
		return nil
	}
	if waitsForSite(r, err) || m.endNotNZB(ctx, r, int64(relID), err) {
		return nil
	}
	if m.handleTaken(ctx, r, int64(relID), err) {
		return nil
	}
	var fe interface{ Final() bool }
	if errors.As(err, &fe) && fe.Final() {
		// The Release can never be sent, so it is turned down and the Slot is searched
		// again, instead of trying five times and staying chosen.
		m.giveUp(ctx, r.Job.Subject.ID, int64(relID), err.Error(), true, domain.Actor{Kind: "job", ID: r.Job.ID})
		r.SetResult(map[string]any{"not_sent": err.Error()})
		return nil
	}
	if err != nil {
		// The last try failed on the Downloader's side (no answer, or resting), so the
		// Slot goes back to wanted and a later search can choose again. An unknown
		// outcome stays for a person.
		if r.Job.MaxAttempts > 0 && r.Job.Attempt >= r.Job.MaxAttempts && !errors.Is(err, ErrUncertain) && !errors.Is(err, ErrAttemptStopped) {
			m.giveUp(ctx, r.Job.Subject.ID, int64(relID), err.Error(), false, domain.Actor{Kind: "job", ID: r.Job.ID})
		}
		return err
	}
	r.SetResult(map[string]any{"download_id": id})
	return nil
}
