package downloads

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
)

// staleGrab is a grab whose choice is gone: the Slot is no longer chosen for
// the Release. Retrying never helps.
type staleGrab struct{ msg string }

func (e staleGrab) Error() string { return e.msg }

func (staleGrab) Final() bool { return true }

func (e releaseRefused) Error() string { return e.msg }

func (releaseRefused) Final() bool { return true }

func (g grabFailed) Error() string {
	s := make([]string, len(g))
	for i, e := range g {
		s[i] = e.Error()
	}
	return strings.Join(s, "; ")
}

// linkRefused finds a refusal of the Release link's address in err, also
// inside the failures of several Downloaders.
func linkRefused(err error) (releaseRefused, bool) {
	var g grabFailed
	if errors.As(err, &g) {
		for _, e := range g {
			if rr, ok := linkRefused(e); ok {
				return rr, true
			}
		}
		return releaseRefused{}, false
	}
	var rr releaseRefused
	if errors.As(err, &rr) && (rr == errLinkLocal || rr == errLinkOtherLocal) {
		return rr, true
	}
	return releaseRefused{}, false
}

func (g grabFailed) Final() bool {
	for _, e := range g {
		var rr releaseRefused
		if !errors.As(e, &rr) {
			return false
		}
	}
	return len(g) > 0
}

// torrentTaken refuses a torrent another Download of HolyArrs still holds, by
// its info hash: listings made per episode can all be one season pack.
type torrentTaken struct{ hash string }

func (torrentTaken) Error() string { return "the torrent belongs to another download" }

// takenHash finds a torrentTaken in err, also inside the failures of several
// Downloaders, and gives its hash. A send that may have gone through is none.
func takenHash(err error) (string, bool) {
	if errors.Is(err, ErrUncertain) {
		return "", false
	}
	var g grabFailed
	if errors.As(err, &g) {
		for _, e := range g {
			if hash, ok := takenHash(e); ok {
				return hash, true
			}
		}
		return "", false
	}
	var tt torrentTaken
	return tt.hash, errors.As(err, &tt)
}

// endTaken ends an episode's grab whose torrent another Download still holds.
// When that Download has a file for the episode, the episode joins it.
// Trying again would only fail until that one is over, so the episode goes back
// to wanted and is searched again at once: the search passes by a torrent that
// is still in use. The Release is not turned down, since it can be sent later,
// and one a person picked for this episode is not swapped for another at once.
func (m *Manager) endTaken(ctx context.Context, slotID, relID int64, err error, by domain.Actor) bool {
	hash, ok := takenHash(err)
	if !ok {
		return false
	}
	db := m.Store.Read()
	if kind, kindErr := mediafiles.SlotKind(ctx, db, slotID); kindErr != nil || kind != "show" {
		return false
	}
	// The listing may have come without a hash; the search needs it to know the torrent.
	if m.Store.Write(ctx, func(tx *sql.Tx) error { return sources.LearnInfoHashTx(tx, relID, hash) }) != nil {
		return false
	}
	if m.joinShared(ctx, slotID, relID, hash, by) {
		return true
	}
	var rel domain.Release
	live, liveErr := m.LiveTorrents(ctx)
	if liveErr != nil || database.Get(ctx, db, "releases", relID, &rel) != nil || rel.InfoHash == nil {
		return false
	}
	if _, held := live[strings.ToLower(*rel.InfoHash)]; !held {
		return false // the search would pick it again: let the Job try again instead
	}
	byHand, handErr := m.Store.HasSlotEventFor(ctx, sources.EventChosenByHand, relID, slotID)
	m.giveUp(ctx, slotID, relID, err.Error(), false, by)
	if handErr == nil && !byHand && m.OnFailed != nil {
		m.OnFailed(ctx, slotID)
	}
	return true
}

// A grab waits siteWait at a time for the card of its Source's site: up to
// siteWaitMost while the site list hasn't arrived, siteGoneMost when it lacks
// the site. After that it fails like any other, never turned down.
const (
	siteWait     = 5 * time.Minute
	siteWaitMost = 24 * time.Hour
	siteGoneMost = time.Hour
)

// waitsForSite puts a grab off while there is no card for its Source's site:
// nothing was asked, and the list may still bring it.
func waitsForSite(r *jobs.Run, err error) bool {
	why, arrives := sources.WhyNoCard(err)
	most := siteGoneMost
	if arrives {
		most = siteWaitMost
	}
	if why == "" || errors.Is(err, ErrUncertain) || time.Since(r.Job.CreatedAt) > most {
		return false
	}
	r.SetResult(withSourceWaits(r, map[string]any{"site_wait": why}))
	r.RunAgain(siteWait)
	return true
}

// A grab waits for a Source that asks it to: the time the Source names, but at
// least a minute the first time, then two, four, eight minutes and so on, so a
// Source that keeps saying no is read a few times in the hour, not every
// minute. Each send waits until at most sourceWaitMost after its first wait. A
// wait that would end later ends the grab at once, with the Release not turned
// down, so the Slot is wanted again and the search can choose.
const sourceWaitMost = time.Hour

// waitsForSource puts a grab off for as long as its Source asked, when a
// Downloader got that answer. No try is used up: trying again sooner would read
// the link again, also when a Downloader before it refused the Release.
func (m *Manager) waitsForSource(ctx context.Context, r *jobs.Run, relID int64, err error) bool {
	wait, ok := sourceWaitIn(err)
	if !ok || errors.Is(err, ErrUncertain) {
		return false
	}
	n, _ := r.Job.Result["source_waits"].(float64)
	// One reading of the clock: with a second one, a first wait of exactly the
	// hour would count as past it.
	now := time.Now()
	first := now
	if since, ok := r.Job.Result["source_wait_since"].(float64); ok && n > 0 {
		first = time.Unix(int64(since), 0)
	}
	after := max(wait.after, sources.Backoff(int(n)+1))
	if now.Sub(first)+after > sourceWaitMost {
		m.giveUp(ctx, r.Job.Subject.ID, relID, err.Error(), false, domain.Actor{Kind: "job", ID: r.Job.ID})
		r.SetResult(map[string]any{"not_sent": err.Error()})
		return true
	}
	note := wait.msg
	var rel domain.Release
	var src domain.Source
	db := m.Store.Read()
	if database.Get(ctx, db, "releases", relID, &rel) == nil && database.Get(ctx, db, "sources", rel.SourceID, &src) == nil {
		note = "The Source " + src.Name + " asked HolyArrs to slow down, so it waits a while"
	}
	r.SetResult(map[string]any{"site_wait": note, "source_waits": n + 1, "source_wait_since": float64(first.Unix())})
	r.RunAgain(after)
	return true
}

// sourceWaitIn finds a Source's wait in err. The send stops at it, so no
// Downloader after it was asked.
func sourceWaitIn(err error) (sourceWait, bool) {
	var g grabFailed
	if errors.As(err, &g) {
		for _, e := range g {
			if w, ok := sourceWaitIn(e); ok {
				return w, true
			}
		}
		return sourceWait{}, false
	}
	var w sourceWait
	return w, errors.As(err, &w)
}

// withSourceWaits adds the Source waits counted so far to res, so that another
// kind of wait in between does not start the count and the hour again.
func withSourceWaits(r *jobs.Run, res map[string]any) map[string]any {
	if res == nil {
		res = map[string]any{}
	}
	for _, k := range []string{"source_waits", "source_wait_since"} {
		if v, ok := r.Job.Result[k]; ok {
			res[k] = v
		}
	}
	return res
}

// notAnNZB is a Source's answer to a Release link that is not a usable NZB: a
// page, a limit notice, a Newznab error or a broken file. Reading the link again
// at once gets the same answer and counts against the Source account (#2312),
// so the grab is not tried again. source marks a Newznab <error>, which is the
// Source speaking for itself, never the Release's fault.
type notAnNZB struct {
	msg    string
	source bool
}

func (e notAnNZB) Error() string { return e.msg }

// onlyNotNZB finds a non-NZB answer in err when it is why the grab failed:
// every Downloader that answered got it, the others did not answer at all.
func onlyNotNZB(err error) (notAnNZB, bool) {
	var g grabFailed
	if errors.As(err, &g) {
		var found notAnNZB
		seen := false
		for _, e := range g {
			if na, ok := onlyNotNZB(e); ok {
				if !seen {
					found, seen = na, true
				}
			} else if !unreachable(e) {
				return notAnNZB{}, false
			}
		}
		return found, seen
	}
	var na notAnNZB
	return na, errors.As(err, &na)
}

// endNotNZB ends a grab whose Source answered with something other than an NZB.
// Reading the link again at once gets the same answer and counts against the
// account (#2312), so the grab ends after one read. The first such answer may be
// a one-off (a limit page), so the Release is only passed over; a second one for
// the same Release on a later grab turns it down and the Slot is searched again.
// A Newznab error speaks for the Source and never turns the Release down.
func (m *Manager) endNotNZB(ctx context.Context, r *jobs.Run, relID int64, err error) bool {
	na, ok := onlyNotNZB(err)
	if !ok {
		return false
	}
	turnDown := !na.source && m.notNZBBefore(ctx, relID)
	m.giveUp(ctx, r.Job.Subject.ID, relID, err.Error(), turnDown, domain.Actor{Kind: "job", ID: r.Job.ID}, map[string]any{notNZBMark: true})
	r.SetResult(map[string]any{"not_sent": err.Error()})
	return true
}
