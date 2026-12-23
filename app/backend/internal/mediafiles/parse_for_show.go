package mediafiles

import (
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// ParseForShow reads the name of a file of one show whose episodes eps are
// known. It is releasename.Parse, except that a season given by its name
// ("Show Rising - 03") is read as that season when that gives episodes the
// season has. What the name says by itself comes first: an air day, a season
// number with that episode in it, or a name that is another show's, one of
// others.
//
// The number after a season's name can also be the show's running number.
// When the season has an episode with that running number too, the name alone
// does not say which is meant, and it is left as it stands unless bySeason
// says the files count by season (see CountsBySeason).
func ParseForShow(name string, h releasename.Hints, show TitleRef, others []TitleRef, order string, eps []EpisodeRef, bySeason bool) releasename.Result {
	r := readForShow(name, h, show, others, order, eps)
	if len(r.found) > 0 && (r.running == nil || bySeason) {
		return r.read
	}
	return r.plain
}

// CountsBySeason says the files of one download count each season from 1
// after its name, rather than by the show's running numbers: one of them
// can only be read that way, or is wanted when read that way and not
// otherwise. A file that can only be a running number settles it the other way.
func CountsBySeason(names []string, show TitleRef, others []TitleRef, order string, eps []EpisodeRef, wanted func(itemID int64) bool) bool {
	if len(show.SeasonNames) == 0 {
		return false
	}
	unwanted := func(e EpisodeRef) bool { return !wanted(e.ItemID) }
	yes := false
	for _, name := range names {
		switch r := readForShow(name, releasename.Hints{}, show, others, order, eps); {
		case len(r.found) == 0 && r.running != nil:
			return false
		case len(r.found) == 0:
		case r.running == nil:
			yes = true
		case !slices.ContainsFunc(r.found, unwanted) && slices.ContainsFunc(r.running, unwanted):
			yes = true
		}
	}
	return yes
}

// showReading is a file name read as it stands (plain) and with its season
// given by name (read). found is the season's episodes read gives, nil when
// that reading does not hold. running is the episodes of the same season its
// numbers give as running numbers, nil when they are not all such numbers or
// are the same episodes.
type showReading struct {
	plain, read    releasename.Result
	found, running []EpisodeRef
}

func readForShow(name string, h releasename.Hints, show TitleRef, others []TitleRef, order string, eps []EpisodeRef) showReading {
	h.Show, show.Kind = true, "show"
	r := showReading{plain: releasename.Parse(name, h)}
	if len(show.SeasonNames) == 0 || r.plain.Kind.Value == releasename.KindDaily || MatchTitle(r.plain, others).Title != nil {
		return r
	}
	sh := r.plain.Show
	if sh != nil && len(sh.Seasons) > 0 {
		if sh.Special || slices.Contains(sh.Seasons, 0) {
			return r
		}
		if found, _ := MatchEpisodes(r.plain, order, eps); len(found) > 0 {
			return r
		}
	}
	read, ok := readNamedSeason(name, h, []TitleRef{show})
	if !ok || isPack(read) || len(read.Show.Seasons) != 1 || len(read.Show.Episodes) == 0 {
		return r
	}
	// Both readings must agree on the numbers: "Show Rising 2 - 05" is not
	// episodes 2 to 5.
	if sh != nil && !slices.Equal(slices.Concat(sh.Episodes, sh.Absolute), read.Show.Episodes) {
		return r
	}
	r.read = read
	season := read.Show.Seasons[0]
	if found, _ := MatchEpisodes(read, order, eps); len(found) == len(read.Show.Episodes) && !slices.ContainsFunc(found, func(e EpisodeRef) bool {
		// Release names that number this season another way (AltSeason) could
		// mean either numbering.
		s, n := e.Named()
		return e.Season != season || s != e.Season || n != e.Episode
	}) {
		r.found = found
	}
	if sh != nil && len(sh.Seasons) > 0 {
		return r
	}
	if running := runningIn(season, read.Show.Episodes, eps); !slices.Equal(running, r.found) {
		r.running = running
	}
	return r
}

// runningIn is the episodes of a season that have the running numbers nums,
// nil unless all do. Where the details source gives no running number, it is
// counted by place.
func runningIn(season int, nums []int, eps []EpisodeRef) []EpisodeRef {
	before := 0
	for _, e := range eps {
		if e.Season > 0 && e.Season < season {
			before++
		}
	}
	var out []EpisodeRef
	for _, n := range nums {
		i := slices.IndexFunc(eps, func(e EpisodeRef) bool {
			return e.Season == season && (e.Absolute == n || e.Absolute == 0 && before+e.Episode == n)
		})
		if i < 0 {
			return nil
		}
		out = append(out, eps[i])
	}
	return out
}
