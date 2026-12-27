package sources

import (
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// lastTryQueries are the extra searches for an episode the normal search
// found nothing usable for. Newznab sites filter season and ep by their own
// tags, which for anime are often wrong or missing, so the number is asked in
// the text alone. The running number is asked too in aired and other orders
// (absolute order asks it in the first search; a daily show has none to ask).
func lastTryQueries(ti mediafiles.Title, q Query, ep *epSlot) []Query {
	named := q
	named.byName, named.other, named.slots = true, nameAsk{}, nil
	out := []Query{named}
	if ti.EpisodeOrder != nil && (*ti.EpisodeOrder == "absolute" || *ti.EpisodeOrder == "daily") {
		return out
	}
	if rq, ok := runningQuery(ti, ep); ok {
		rq.byName, rq.drops = true, q.drops
		out = append(out, rq)
	}
	return out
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
