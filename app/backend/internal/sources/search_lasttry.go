package sources

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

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
	named := q
	named.byName, named.other, named.slots = true, nameAsk{}, nil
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
	out = append(out, rq)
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
