package sources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// yearEnd is the year a Library name carries to stand apart from another
// show of the same name ("Some Show (2023)"); release names often leave it out.
var yearEnd = regexp.MustCompile(`\s*\((?:19|20)\d\d\)$`)

// lastTryQueries are the extra searches for an episode the normal search
// found nothing usable for. Newznab sites filter season and ep by their own
// tags, which for anime are often wrong or missing, so the number is asked in
// the text alone. The running number is asked too in aired and other orders
// (absolute order asks it in the first search; a daily show has none to ask).
// It is asked under the show's own name when that is plain letters, and not at
// all when another Library show carries the name: "Name - 02" says nothing
// about which of the two it is. A year in the name stays in the text: the name
// has it because another show goes by the same name, in the Library or not.
func lastTryQueries(ctx context.Context, ti mediafiles.Title, q Query, ep *epSlot) []Query {
	named := q // with its other names: an anime is often listed under its romanised one
	named.byName, named.slots = true, nil
	out := []Query{named}
	// Words a person saved on the show are always asked, not only when they are
	// among the few other names. The callback never fails.
	_ = askSaved(ti, named, "", func(x Query) error { out = append(out, x); return nil })
	if ti.EpisodeOrder != nil && (*ti.EpisodeOrder == "absolute" || *ti.EpisodeOrder == "daily") {
		return out
	}
	rq, ok := runningQuery(ti, ep)
	if !ok {
		return out
	}
	name := strings.TrimSuffix(rq.Title, fmt.Sprintf(" %02d", rq.running))
	if own := ti.SearchName(); plainName(own) != "" {
		name, rq.Title = own, fmt.Sprintf("%s %02d", own, rq.running)
	}
	if q.other.shared != nil {
		if shared, _ := q.other.shared(ctx, yearEnd.ReplaceAllString(name, "")); shared {
			return out
		}
	}
	rq.byName, rq.drops = true, q.drops
	number := fmt.Sprintf(" %02d", rq.running)
	for _, a := range q.Aliases {
		if plain := plainName(a); len(strings.ReplaceAll(plain, " ", "")) >= minNameLetters {
			rq.Aliases = append(rq.Aliases, plain+number)
		}
	}
	rq.other.n = q.other.n
	if q.other.shared != nil {
		rq.other.shared = func(ctx context.Context, name string) (bool, bool) {
			shared, _ := q.other.shared(ctx, strings.TrimSuffix(name, number))
			return shared, shared // a shared name is not asked at all, as above
		}
	}
	return append(out, rq)
}

// lastTryEvery is how long an automatic search waits before it makes the last
// try for the same Slot again: a week, less the few hours a nightly run drifts.
const lastTryEvery = 7*24*time.Hour - 12*time.Hour

// lastTries is when each Slot's last try was made, so an episode no Source has
// does not cost its extra requests every night. It goes by Slot, since each
// Version of an episode is searched for itself. It is only kept in memory:
// after a restart a Slot has one try more.
type lastTries struct {
	mu sync.Mutex
	at map[int64]time.Time
}

// due says whether an automatic search of the Slot, which was in the state
// from, makes the last try: the first time, then once a week. After a failed
// or turned down copy it always does, as another one is needed now (see forget
// for one that comes by way of a season search).
func (l *lastTries) due(slotID int64, from mediafiles.SlotState, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	at, made := l.at[slotID]
	return from == mediafiles.SlotFailed || from == mediafiles.SlotRejected || !made || now.Sub(at).Abs() >= lastTryEvery
}

// made notes a last try that asked so many Sources, and forgets those long
// past. One that asked none is not noted, nor one for a person's list: a list
// takes nothing, so the next automatic search still has to look.
func (l *lastTries) made(slotID int64, asked int, list bool, now time.Time) {
	if asked == 0 || list {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.at == nil {
		l.at = map[int64]time.Time{}
	}
	maps.DeleteFunc(l.at, func(_ int64, at time.Time) bool { return now.Sub(at) >= lastTryEvery })
	l.at[slotID] = now
}

// forget lets the next automatic search of a Slot make the last try.
func (l *lastTries) forget(slotID int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.at, slotID)
}

// errNotAsked is a last try a Source was left out of: nothing was sent, so it
// neither answered nor failed.
var errNotAsked = errors.New("not asked: nothing new to ask, or its search limit is near")

// slowsDown says a Source asked to be left alone: it limits or blocks searches.
func slowsDown(err error) bool {
	var se *Error
	return errors.As(err, &se) && (se.Kind == KindRateLimited || se.Kind == KindBlocked)
}

// lastTry asks them one at a time, the kept-back Sources last, and stops as
// soon as done says something can be taken. A person's list (show) asks every
// Source at once.
func lastTry(queries []Query, show bool, done func() bool, ask func(Query) ([]found, error), take func([]found) error) error {
	passes := []askPass{askFirst, askKept}
	if show {
		passes = []askPass{askEvery}
	}
	for _, p := range passes {
		for _, q := range queries {
			if done() {
				return nil
			}
			q.pass = p
			more, err := ask(q)
			if err != nil {
				return err
			}
			if len(more) > 0 {
				if err := take(more); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// anyPassed says whether any Release passed, for a list a person chooses from.
func anyPassed(vs []mediafiles.Verdict) bool {
	return slices.ContainsFunc(vs, func(v mediafiles.Verdict) bool { return v.Passed })
}
