package sources

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Listings that cannot be what they say. In December 2026 a hacked EZTV led
// thousands of episodes to a ZIP of Windows programs (#3317).

// fakeRule is the reason's rule on every listing refused here. A stored
// Release with it keeps its info hash refused (hashesKept).
const fakeRule = "fake_listing"

const (
	// sharedHashNames is how many unrelated names one torrent may not have.
	// Two can be one thing under its translated title.
	sharedHashNames = 3
	// A ZIP named after each episode differs by a few bytes from the next.
	// Of 2,514 real EZTV listings never more than 2 were within 16 KB. Below
	// fakeMinSize songs are close by chance.
	sameSizeSpan  = 256
	sameSizeNames = 5
	fakeMinSize   = mediafiles.MinVideo
	// sameHashKey keeps the names of the listings of a stored Release's
	// torrent that dedupe left out.
	sameHashKey = "same_hash"
)

// refuseFake refuses torrents whose listing cannot be true: a magnet that
// names a program or an archive, many unrelated releases of nearly one size in
// an answer (markSameSize), or one info hash under unrelated names, now or in
// an earlier search. A person can still pick one.
func (s *Searcher) refuseFake(ctx context.Context, ti mediafiles.Title, all []found, vs []mediafiles.Verdict) {
	if !slices.ContainsFunc(vs, func(v mediafiles.Verdict) bool { return v.Passed }) {
		return
	}
	byHash := map[string][]int{}
	why := make([]string, len(vs))
	for i := range vs {
		it := all[i].item
		if it.Protocol != "torrent" {
			continue
		}
		why[i] = cmp.Or(magnetNamesNoMedia(it.Link, ti.Kind), it.SameSize)
		if h := strings.ToLower(listingHash(it.InfoHash, it.Link)); h != "" {
			byHash[h] = append(byHash[h], i)
		}
	}
	kept := s.hashesKept(ctx, byHash)
	own := ownNames(ti)
	for h, idx := range byHash {
		names := kept[h].names
		for _, i := range idx {
			names = append(append(names, all[i].item.Title), all[i].sameHash...)
		}
		shared := ""
		if apart := unrelated(names, own, sharedHashNames); len(apart) == sharedHashNames {
			shared = fmt.Sprintf("this torrent is also listed under unrelated names, such as %q", otherThan(apart, all[idx[0]].item.Title))
		} else if kept[h].fake {
			shared = "this torrent was already refused as a fake listing"
		}
		for _, i := range idx {
			why[i] = cmp.Or(why[i], shared)
		}
	}
	for i, w := range why {
		if w == "" {
			continue
		}
		vs[i].Passed, vs[i].Outcome, vs[i].HoldUntil = false, "refused", nil
		vs[i].Reasons = append(vs[i].Reasons, mediafiles.Reason{Step: "hard", Rule: fakeRule, Effect: "fail", Detail: w})
	}
}

// heldFake says the Release a Slot waits on turned out to be a fake listing
// during the wait.
func (s *Searcher) heldFake(ctx context.Context, slotID, releaseID int64) bool {
	f, ok := s.storedFound(ctx, releaseID, false)
	c, err := s.loadSlot(ctx, slotID)
	if !ok || err != nil {
		return false
	}
	vs := []mediafiles.Verdict{{Passed: true}}
	s.refuseFake(ctx, c.ti, []found{f}, vs)
	return !vs[0].Passed
}

// markSameSize marks the torrents of one Source's answer that lie within a few
// bytes of each other under unrelated names. The whole answer is looked at,
// before known releases are left out. Sizes that are all the same are not
// counted: sites round them, or make one up when they have none.
func markSameSize(items []Item) []Item {
	at := make([]int, 0, len(items))
	for i, it := range items {
		if it.Protocol == "torrent" && it.Size >= fakeMinSize {
			at = append(at, i)
		}
	}
	slices.SortFunc(at, func(a, b int) int { return cmp.Compare(items[a].Size, items[b].Size) })
	for from, to := 0, 0; from < len(at); from++ {
		for to < len(at) && items[at[to]].Size-items[at[from]].Size < sameSizeSpan {
			to++
		}
		near := at[from:to]
		if len(near) < sameSizeNames || items[near[0]].Size == items[near[len(near)-1]].Size || items[near[len(near)-1]].SameSize != "" && items[near[0]].SameSize != "" {
			continue
		}
		names := make([]string, 0, 50) // enough to tell, however long the answer
		for _, i := range near[:min(len(near), cap(names))] {
			names = append(names, items[i].Title)
		}
		apart := unrelated(names, nil, sameSizeNames)
		if len(apart) < sameSizeNames {
			continue
		}
		for _, i := range near {
			items[i].SameSize = fmt.Sprintf("its indexer lists unrelated releases at nearly the same size, such as %q", otherThan(apart, items[i].Title))
		}
	}
	return items
}

// magnetNamesNoMedia says a magnet's own name is a program, or for a movie or
// a show an archive. Sites add their name in brackets after it.
func magnetNamesNoMedia(link, kind string) string {
	if !strings.HasPrefix(strings.ToLower(link), "magnet:?") {
		return ""
	}
	q, _ := url.ParseQuery(link[len("magnet:?"):])
	name := strings.TrimSpace(q.Get("dn"))
	if i := strings.LastIndexByte(name, '['); i > 0 && strings.HasSuffix(name, "]") {
		name = strings.TrimSpace(name[:i])
	}
	archive, _ := importer.ArchiveKind(name)
	if archive == "" && !strings.EqualFold(path.Ext(name), ".rar") || kind == "artist" {
		if p := releasename.Parse(name, releasename.Hints{}); !p.Has("executable") {
			return ""
		}
	}
	return fmt.Sprintf("its magnet link leads to %q, not to media", name)
}

// ownNames are the names of a Title, as compared: its release under another of
// them is the same thing.
func ownNames(ti mediafiles.Title) map[string]bool {
	out := map[string]bool{releasename.CleanName(ti.SearchName()): true}
	for _, a := range ti.SearchAliases() {
		out[releasename.CleanName(a)] = true
	}
	delete(out, "")
	return out
}

// unrelated picks up to most names of which no two can be the same content.
// The widest come first, so a season pack also listed as its episodes is one.
func unrelated(names []string, own map[string]bool, most int) []string {
	type one struct {
		name  string
		title string
		show  releasename.ShowNumbers
	}
	list := make([]one, 0, len(names))
	for _, n := range names {
		p := releasename.Parse(n, releasename.Hints{})
		o := one{name: n, title: releasename.CleanName(p.Title.Value)}
		if o.title == "" {
			continue
		}
		for n := range own {
			if o.title == n || strings.Contains(n, " ") && strings.Contains(" "+o.title+" ", " "+n+" ") {
				o.title = "\x00"
				break
			}
		}
		if p.Show != nil {
			o.show = *p.Show
		}
		list = append(list, o)
	}
	single := func(o one) int {
		return min(1, len(o.show.Episodes)+len(o.show.Absolute)+len(o.show.AirDate))
	}
	slices.SortStableFunc(list, func(a, b one) int {
		return cmp.Or(cmp.Compare(single(a), single(b)), cmp.Compare(len(b.show.Seasons), len(a.show.Seasons)), cmp.Compare(len(b.show.Episodes), len(a.show.Episodes)))
	})
	var apart []one
	for _, o := range list {
		if len(apart) < most && !slices.ContainsFunc(apart, func(p one) bool {
			return sameTitle(o.title, p.title) && sameNumbers(o.show, p.show)
		}) {
			apart = append(apart, o)
		}
	}
	out := make([]string, len(apart))
	for i, o := range apart {
		out[i] = o.name
	}
	return out
}

// sameTitle says one name holds the other whole, as "Original / Translated" does.
func sameTitle(a, b string) bool {
	a, b = " "+a+" ", " "+b+" "
	return strings.Contains(a, b) || strings.Contains(b, a)
}

// sameNumbers says no number both names give rules out the same content.
func sameNumbers(a, b releasename.ShowNumbers) bool {
	meet := func(m, n []int) bool {
		return len(m) == 0 || len(n) == 0 || slices.ContainsFunc(m, func(v int) bool { return slices.Contains(n, v) })
	}
	return meet(a.Seasons, b.Seasons) && meet(a.Episodes, b.Episodes) && meet(a.Absolute, b.Absolute) &&
		(a.AirDate == "" || b.AirDate == "" || a.AirDate == b.AirDate)
}

// otherThan is the first name that is not this one.
func otherThan(names []string, this string) string {
	for _, n := range names {
		if n != this {
			return n
		}
	}
	return this
}
