package library

import (
	"cmp"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// asOld is an episode as an OldEpisode, so two lists of one show are compared
// by the rule that places an old app's files (sameEpisode).
func asOld(e mediafiles.Item) OldEpisode {
	r := mediafiles.RefOf(e)
	return OldEpisode{Season: r.Season, Number: r.Episode, AirDate: airDay(e), Title: r.Name}
}

// PairEpisodes says which episodes of another source's list (to) each episode
// here (from) is, by id, in episode order. One of them can be several there, as
// parts of it, and several can be one there. known are pairs an earlier list
// gave. In this order: air day and name; a known pair; the same number on the
// same day; the only episode of a day in both; the same number, unless it is
// plainly another episode. An episode left out has no match.
func PairEpisodes(from, to []mediafiles.Item, known map[int64]int64) map[int64][]int64 {
	type link struct {
		from, to int64
		part     int
	}
	var links []link
	add := func(l link) {
		if !slices.ContainsFunc(links, func(x link) bool { return x.from == l.from && x.to == l.to }) {
			links = append(links, l)
		}
	}
	count := func(eps []mediafiles.Item) map[string]int {
		names := map[string]int{}
		for _, e := range eps {
			names[plainName(asOld(e).Title)]++
		}
		return names
	}
	here, there := indexEpisodes(from), indexEpisodes(to)
	names := count(from)
	for _, e := range from {
		if id, part := sameEpisode(asOld(e), there, names); id != 0 {
			add(link{e.ID, id, part})
		}
	}
	names = count(to)
	for _, e := range to {
		if id, part := sameEpisode(asOld(e), here, names); id != 0 {
			add(link{id, e.ID, part})
		}
	}
	// Several on one are its parts; without part numbers they only share a
	// name and a day, and stay open.
	fromN, toN := map[int64]int{}, map[int64]int{}
	for _, l := range links {
		fromN[l.from]++
		toN[l.to]++
	}
	out, taken := map[int64][]int64{}, map[int64]bool{}
	pair := func(a, b int64) { out[a], taken[b] = append(out[a], b), true }
	for _, l := range links {
		if fromN[l.from] > 1 && toN[l.to] > 1 || (fromN[l.from] > 1 || toN[l.to] > 1) && l.part == 0 {
			continue
		}
		pair(l.from, l.to)
	}
	byID, order := map[int64]mediafiles.Item{}, map[int64]int{}
	for i, e := range to {
		byID[e.ID], order[e.ID] = e, i
	}
	another := func(a, b mediafiles.Item) bool { return anotherEpisode(b, []OldEpisode{asOld(a)}, to) }
	for _, e := range from {
		if b, ok := byID[known[e.ID]]; ok && out[e.ID] == nil && !taken[b.ID] && !another(e, b) {
			pair(e.ID, b.ID)
		}
	}
	number := func(e mediafiles.Item) (mediafiles.Item, bool) {
		o := asOld(e)
		b, ok := there.number[[2]int{o.Season, o.Number}]
		return b, ok && out[e.ID] == nil && !taken[b.ID]
	}
	for _, e := range from {
		if b, ok := number(e); ok && airDay(e) != "" && airDay(e) == airDay(b) {
			pair(e.ID, b.ID)
		}
	}
	only := func(eps []mediafiles.Item) (mediafiles.Item, bool) {
		eps = slices.DeleteFunc(slices.Clone(eps), func(e mediafiles.Item) bool { return mediafiles.RefOf(e).Season <= 0 })
		if len(eps) != 1 {
			return mediafiles.Item{}, false
		}
		return eps[0], true
	}
	for day, eps := range here.day {
		a, okA := only(eps)
		b, okB := only(there.day[day])
		if okA && okB && out[a.ID] == nil && !taken[b.ID] {
			pair(a.ID, b.ID)
		}
	}
	for _, e := range from {
		if b, ok := number(e); ok && !another(e, b) {
			pair(e.ID, b.ID)
		}
	}
	for _, ids := range out {
		slices.SortFunc(ids, func(a, b int64) int { return cmp.Compare(order[a], order[b]) })
	}
	return out
}

// NumbersDiffer says an old app's numbers name other episodes here: one of
// them is another episode's own number, or several name none at all. Numbers
// that can stand beside the ones here (planAliases) are no difference. today
// (YYYY-MM-DD) leaves out episodes still to air, which a source may not list.
func NumbersDiffer(eps []mediafiles.Item, old []OldEpisode, today string) bool {
	names := map[string]int{}
	for _, o := range old {
		names[plainName(o.Title)]++
	}
	index, owner := indexEpisodes(eps), numberOwners(eps)
	missing := 0
	for _, o := range old {
		if o.Season <= 0 || o.Number <= 0 || o.AirDate == "" || o.AirDate > today {
			continue
		}
		own, has := owner[[2]int{o.Season, o.Number}]
		id, _ := sameEpisode(o, index, names)
		switch {
		case has && (id != 0 && id != own.ID || id == 0 && anotherEpisode(own, []OldEpisode{o}, eps)):
			return true
		case !has && id == 0:
			missing++
		}
	}
	return missing > 2
}

// ListAgrees says a source's episodes are the old app's own list: most of its
// episodes have the same number and name there.
func ListAgrees(eps []mediafiles.Item, old []OldEpisode) bool {
	index, same := indexEpisodes(eps), 0
	for _, o := range old {
		if e, ok := index.number[[2]int{o.Season, o.Number}]; ok && plainName(asOld(e).Title) == plainName(o.Title) {
			same++
		}
	}
	return same*2 > len(old)
}

// numberOwners is the episode each season and number names here; the numbers
// release names use win.
func numberOwners(eps []mediafiles.Item) map[[2]int]mediafiles.Item {
	owner := map[[2]int]mediafiles.Item{}
	for _, e := range eps {
		r := mediafiles.RefOf(e)
		owner[[2]int{r.Season, r.Episode}] = e
	}
	for _, e := range eps {
		s, n := mediafiles.RefOf(e).Named()
		owner[[2]int{s, n}] = e
	}
	return owner
}

// OldNumbersHere turns numbers an old app gives (off) into the stored season
// and episode of the same episodes here. all is the app's whole list. An
// episode that is several there is meant only when all of them are. A number
// whose episode is not found here counts as it stands, unless it names another
// episode here: open is how many of those there are.
func OldNumbersHere(eps []mediafiles.Item, all []OldEpisode, off [][2]int) (here [][2]int, open int) {
	names := map[string]int{}
	for _, o := range all {
		names[plainName(o.Title)]++
	}
	index, owner := indexEpisodes(eps), numberOwners(eps)
	listed, is := map[[2]int]OldEpisode{}, map[[2]int]int64{}
	parts := map[int64]int{} // how many old episodes each one here is
	for _, o := range all {
		key := [2]int{o.Season, o.Number}
		listed[key] = o
		if id, _ := sameEpisode(o, index, names); id != 0 {
			is[key] = id
			parts[id]++
		}
	}
	add := func(e mediafiles.Item) {
		r := mediafiles.RefOf(e)
		here = append(here, [2]int{r.Season, r.Episode})
	}
	byID := map[int64]mediafiles.Item{}
	for _, e := range eps {
		byID[e.ID] = e
	}
	hit := map[int64]int{}
	for _, key := range off {
		if id := is[key]; id != 0 {
			if hit[id]++; hit[id] == parts[id] {
				add(byID[id])
			}
			continue
		}
		e, ok := owner[key]
		if !ok {
			continue // an episode this source does not list
		}
		o, known := listed[key]
		if parts[e.ID] > 0 || known && anotherEpisode(e, []OldEpisode{o}, eps) {
			open++
			continue
		}
		add(e)
	}
	return here, open
}
