package sources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// sharedHashNames is how many unrelated names make a torrent's listing
// unbelievable (#3317). Two can be one thing under its translated title.
const sharedHashNames = 3

// refuseSharedHash refuses a passing torrent whose info hash is also listed,
// now or in an earlier search, under unrelated names: one torrent cannot be
// all of them. A person can still pick it.
func (s *Searcher) refuseSharedHash(ctx context.Context, all []found, vs []mediafiles.Verdict) {
	passing := map[string][]int{} // hash -> passing candidates
	for i := range vs {
		it := all[i].item
		if h := strings.ToLower(listingHash(it.InfoHash, it.Link)); vs[i].Passed && it.Protocol == "torrent" && h != "" {
			passing[h] = append(passing[h], i)
		}
	}
	if len(passing) == 0 {
		return
	}
	names := s.storedNames(ctx, passing)
	for h, idx := range passing {
		var apart []releasename.Result
		var example string
		for _, i := range idx {
			names[h] = append(append(names[h], all[i].item.Title), all[i].sameHash...)
		}
		for _, n := range names[h] {
			p := releasename.Parse(n, releasename.Hints{})
			if releasename.CleanName(p.Title.Value) == "" || slices.ContainsFunc(apart, func(o releasename.Result) bool { return !unrelatedNames(o, p) }) {
				continue
			}
			apart = append(apart, p)
			if n != all[idx[0]].item.Title {
				example = n
			}
			if len(apart) == sharedHashNames {
				break
			}
		}
		if len(apart) < sharedHashNames {
			continue
		}
		for _, i := range idx {
			vs[i].Passed, vs[i].Outcome, vs[i].HoldUntil = false, "refused", nil
			vs[i].Reasons = append(vs[i].Reasons, mediafiles.Reason{Step: "hard", Rule: "shared_hash", Effect: "fail",
				Detail: fmt.Sprintf("this torrent is also listed under unrelated names, for example %q", example)})
		}
	}
}

// unrelatedNames says two release names cannot be the same content: their
// titles differ and neither holds the other, or they number other episodes.
func unrelatedNames(a, b releasename.Result) bool {
	x, y := " "+releasename.CleanName(a.Title.Value)+" ", " "+releasename.CleanName(b.Title.Value)+" "
	if !strings.Contains(x, y) && !strings.Contains(y, x) {
		return true
	}
	if a.Show == nil || b.Show == nil {
		return false
	}
	apart := func(m, n []int) bool {
		return len(m) > 0 && len(n) > 0 && !slices.ContainsFunc(m, func(v int) bool { return slices.Contains(n, v) })
	}
	return apart(a.Show.Seasons, b.Show.Seasons) || apart(a.Show.Episodes, b.Show.Episodes)
}
