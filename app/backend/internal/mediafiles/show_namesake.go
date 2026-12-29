package mediafiles

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// CouldBeShow says a Release matched to the show t could as well be other's:
// its name gives no year and is one of other's names too. A year mark in
// other's name ("Show (2023)") does not help, as the Release leaves it out; a
// country mark does, as Releases of such a show carry it ("The Office US"), so
// "The Office" is the plain-named show's. A name that is t's main one is not
// other's when other only has it among its other names, which are many and
// loose. A name spelled as t's main one, article included, is t's when no name
// of other's starts that way ("Innocent" beside "The Innocent"). A Release
// posted before other began is not other's.
func CouldBeShow(p releasename.Result, t, other TitleRef, posted time.Time) bool {
	sameYear := p.Year.Value == t.Year && other.Year == t.Year // the year tells nothing then
	if p.Year.Value > 0 && t.Year > 0 && !sameYear || other.Year > 0 && !posted.IsZero() && posted.Year() < other.Year {
		return false
	}
	if MatchRelease(p, []TitleRef{other}).Title == nil {
		return false
	}
	name := releasename.CleanName(p.Title.Value)
	called := func(t TitleRef) bool { return nameMatch(&t, name) || tagYear(&t, name) > 0 }
	if called(TitleRef{Name: t.Name}) && !called(TitleRef{Name: other.Name}) {
		return false
	}
	art := releasename.Article(p.Title.Value)
	if called(TitleRef{Name: t.Name}) && releasename.Article(t.Name) == art &&
		!slices.ContainsFunc(append([]string{other.Name}, other.Aliases...), func(n string) bool {
			return releasename.Article(n) == art && called(TitleRef{Name: n})
		}) {
		return false
	}
	return called(other) || !nameMatch(&t, name)
}

// NamedEpisode is what the episode name in a Release says about one show.
type NamedEpisode struct {
	Episode EpisodeRef // the episode it holds, when Fits
	Fits    bool       // that episode has this name
	Moved   bool       // it was found by its name; the number is another episode's
	Maybe   bool       // Fits, another episode has the name, or the numbered one's name is not known
	Known   bool       // the show has the numbered episode, with a name to compare
}

// numberedName is a stand-in such as "Episodio 5".
var numberedName = regexp.MustCompile(`^\s*\p{L}+\.?\s*\d+\s*$`)

// EpisodeNamed sets the episode name of a single-episode Release against the
// episodes of a show. ok is false when the Release gives none long enough to
// tell shows apart.
func EpisodeNamed(p releasename.Result, eps []EpisodeRef) (n NamedEpisode, ok bool) {
	if p.Show == nil || p.Kind.Value != releasename.KindEpisode || len(p.Show.Seasons) != 1 || len(p.Show.Episodes) != 1 {
		return n, false
	}
	f := releasename.FormOf(p.Show.Name)
	if f.Cut || len([]rune(f.Plain)) < minHead {
		return n, false
	}
	agrees := func(e EpisodeRef) bool { return f.Agrees(sourceForm(e.Name)) || headIs(e, f) }
	n.Maybe = slices.ContainsFunc(eps, agrees)
	for _, e := range eps {
		s, x := e.Named()
		if (s != p.Show.Seasons[0] || x != p.Show.Episodes[0]) && (e.Season != p.Show.Seasons[0] || e.Episode != p.Show.Episodes[0]) {
			continue
		}
		// A name in another script than the Release's can't be compared.
		if sourceForm(e.Name).Plain == "" || numberedName.MatchString(e.Name) || hasLatin(p.Show.Name) && !hasLatin(e.Name) {
			n.Maybe = true
		} else {
			n.Known = true
		}
	}
	if found, _ := MatchEpisodes(p, OrderAired, eps); len(found) == 1 {
		n.Episode, n.Fits, n.Moved = found[0], agrees(found[0]), ByName(p, found[0])
	}
	return n, true
}

// minShortName is how many letters and digits a name too short for
// EpisodeNamed needs to say anything. It also needs two words: one word, such
// as "Pilot" or "Finale", can be any show's or say something about the file.
const minShortName = 6

// ShortEpisodeName finds the episode of another show that a single-episode
// Release holds by a name too short for EpisodeNamed: it is exactly the name
// of that show's episode of the same number, t's episode of that number has
// a name, and no episode of t's has this one.
func ShortEpisodeName(p releasename.Result, t, other []EpisodeRef) (EpisodeRef, bool) {
	if p.Show == nil || p.Kind.Value != releasename.KindEpisode || len(p.Show.Seasons) != 1 || len(p.Show.Episodes) != 1 {
		return EpisodeRef{}, false
	}
	f := releasename.FormOf(p.Show.Name)
	if n := len([]rune(f.Plain)); f.Cut || n < minShortName || n >= minHead || len(strings.Fields(p.Show.Name)) < 2 {
		return EpisodeRef{}, false
	}
	numbered := func(e EpisodeRef) bool { return e.ownNumber(p.Show.Seasons[0], p.Show.Episodes[0]) }
	named := func(e EpisodeRef) bool {
		return sourceForm(e.Name).Plain != "" && !numberedName.MatchString(e.Name) && hasLatin(e.Name)
	}
	if !slices.ContainsFunc(t, func(e EpisodeRef) bool { return numbered(e) && named(e) }) ||
		slices.ContainsFunc(t, func(e EpisodeRef) bool { return f.Agrees(sourceForm(e.Name)) || headIs(e, f) }) {
		return EpisodeRef{}, false
	}
	i := slices.IndexFunc(other, func(e EpisodeRef) bool { return numbered(e) && sourceForm(e.Name).Plain == f.Plain })
	if i < 0 {
		return EpisodeRef{}, false
	}
	return other[i], true
}

func hasLatin(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

// PastTheEnd says a Release of the episodes found of one show can't be of
// another that is over: it has no episode of those numbers, and they come later
// in their show than it has episodes at all, so numbering its seasons another
// way doesn't give it one either (only splitting its episodes would). A day counts when it is after its last one.
func PastTheEnd(p releasename.Result, found, eps, other []EpisodeRef) bool {
	total, last := 0, ""
	for _, e := range other {
		// Groups number specials on from the last episode.
		if e.Season > 0 || p.Kind.Value == releasename.KindAbsolute {
			total++
			last = max(last, e.AirDay)
		}
	}
	if total == 0 || len(found) == 0 {
		return false
	}
	if theirs, _ := MatchEpisodes(p, OrderAired, other); len(theirs) > 0 {
		return false
	}
	if p.Kind.Value == releasename.KindDaily {
		return last != "" && p.Show.AirDate > last
	}
	return !slices.ContainsFunc(found, func(f EpisodeRef) bool {
		place := 0
		for _, e := range eps {
			if e.Season > 0 && (e.Season < f.Season || e.Season == f.Season && e.Episode <= f.Episode) {
				place++
			}
		}
		return f.Season == 0 || place <= total
	})
}
