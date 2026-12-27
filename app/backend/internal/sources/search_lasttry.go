package sources

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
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
// about which of the two it is.
func lastTryQueries(ctx context.Context, ti mediafiles.Title, q Query, ep *epSlot) []Query {
	named := q // with its other names: an anime is often listed under its romanised one
	named.byName, named.slots = true, nil
	out := []Query{named}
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
		if plain := plainName(a); plain != "" {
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

// lastTryWeek is how often, in days, the last try is repeated for an episode
// nothing is ever found for.
const lastTryWeek = 7

// lastTryDue says whether a search HolyArrs runs on its own makes the last
// try: the first time the episode is searched, then once a week, so an episode
// no Source has does not cost its extra requests every night. The day of the
// week goes by the Item's id, which spreads them.
func lastTryDue(last *time.Time, itemID int64, now time.Time) bool {
	week := func(t time.Time) int64 { return (t.Unix()/86400 + itemID) / lastTryWeek }
	return last == nil || week(*last) != week(now)
}

// lastTryParam marks an episode search HandleSeason queued whose last try is
// due: the season search has already noted the episode as searched.
const lastTryParam = "last_try"

// lastTryNow says whether an automatic search of a Slot that was in the state
// from makes the last try. After a failed or turned down copy it always does:
// that copy may have come from it, and another one is needed now.
func lastTryNow(r *jobs.Run, from mediafiles.SlotState, it mediafiles.Item, now time.Time) bool {
	marked, _ := r.Job.Params[lastTryParam].(bool)
	return marked || from != mediafiles.SlotWanted || lastTryDue(it.LastSearchedAt, it.ID, now)
}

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
