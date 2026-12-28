package sources

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// otherYearKey marks a stored Release that only a search under another year
// found, so judging it again still looks for the film that year may belong to.
const otherYearKey = "other_year"

// movieIDsKey holds the ids the Source gave for a movie's Release. One refused
// for being another film's is then still refused when it is judged again.
const movieIDsKey = "movie_ids"

// readMovieIDs takes back the ids of a movie's stored Release.
func (it *Item) readMovieIDs(parsed map[string]any) {
	ids, _ := parsed[movieIDsKey].(map[string]any)
	tmdb, _ := ids["tmdb"].(float64)
	it.TMDb = int(tmdb)
	it.IMDb, _ = ids["imdb"].(string)
}

// filmsPage is how many films a lookup gives at most. A full page may leave
// some out.
const filmsPage = 20

// otherYearQueries are the extra searches for a movie the normal search found
// nothing usable for. Releases often carry the year a film was first shown at
// a festival or in its own country, one off the year the metadata gives, and
// most sites find nothing when the year in the text is wrong. So the year
// before is asked, then the year after unless that is still to come.
//
// One other name is asked, and only where the movie's own finds nothing, so a
// Source gets two requests for each year at most. Nothing is asked for a movie
// that cannot be told apart from another film of that name.
func (s *Searcher) otherYearQueries(ti mediafiles.Title, q Query, now time.Time) []Query {
	if q.Year <= 0 || ti.SourceIDs["tmdb"] == "" || s.SearchMovies == nil {
		return nil
	}
	var out []Query
	for _, year := range []int{q.Year - 1, q.Year + 1} {
		if year > now.Year() {
			continue
		}
		x := q
		x.Year, x.byName, x.slots = year, true, nil
		x.IMDb, x.TMDb = "", 0 // the ids were asked already
		x.other.n, x.other.wanted = min(q.other.n, 1), 0
		out = append(out, x)
	}
	return out
}

// siteAsksYear says a built-in site is sent the movie's year. One that is
// asked by name alone has nothing new to say about another year.
func siteAsksYear(site string) bool {
	if card := siteCard(site); card != nil {
		return card.SearchText == ""
	}
	return !slices.Contains([]string{"tokyotoshokan", "bangumimoe", "bigfangroup"}, site)
}

// nearYear keeps what a search under another year found whose name carries a
// year at most one off the movie's, and marks it. A name with no year is left
// out: such a search is a guess, and nothing in the name backs it up.
func nearYear(all []found, year int) []found {
	var out []found
	for _, f := range all {
		y := releasename.Parse(f.item.Title, releasename.Hints{Size: f.item.Size}).Year.Value
		if y < year-1 || y > year+1 {
			continue
		}
		f.item.OtherYear = y != year
		out = append(out, f)
	}
	return out
}

// otherYearFilm checks a Release found under another year than the movie's. A
// film of the same name that is as near to that year as the movie is may be
// the one released, so the Release waits for a person to pick. So it does when
// the films of that name could not all be looked up, or the movie itself is not
// among them. library is the other movies.
func (s *Searcher) otherYearFilm(ctx context.Context, seen map[string]filmLookup, ti mediafiles.Title, it Item, p releasename.Result, m mediafiles.Match, library []mediafiles.TitleRef) mediafiles.Match {
	if m.Conf == releasename.Guess || sameMovieID(ti, it) {
		return m
	}
	if otherMovieID(ti, it) {
		return mediafiles.Match{Conf: releasename.Unknown, Detail: "the Source's id for it is another movie's"}
	}
	doubt := func(why string) mediafiles.Match {
		m.Conf, m.Detail = releasename.Guess, m.Detail+"; "+why
		return m
	}
	if o := mediafiles.MatchTitle(p, library).Title; o != nil {
		return doubt(fmt.Sprintf("%q (%d) is also called that", o.Name, o.Year))
	}
	got := s.filmsCalled(ctx, seen, p)
	if got.err != nil {
		return doubt("other films of that name could not be looked up")
	}
	name, own := releasename.CleanName(p.Title.Value), releasename.CleanName(ti.SearchName())
	known := false
	for _, f := range got.films {
		id := f.IDs["tmdb"]
		if id != "" && id == ti.SourceIDs["tmdb"] {
			known = true
			continue
		}
		// A film with no year yet may be of any year.
		if id == "" || f.Year != 0 && (f.Year < p.Year.Value-1 || f.Year > p.Year.Value+1) {
			continue
		}
		for _, n := range append([]string{f.Name}, f.OtherNames...) {
			if releasename.SameName(n, name) || releasename.SameName(n, own) {
				return doubt(fmt.Sprintf("another film is called %q (%d)", n, f.Year))
			}
		}
	}
	if !known {
		return doubt("the films looked up by that name do not hold this one")
	}
	if len(got.films) >= filmsPage {
		return doubt("too many films have a name like that to check them all")
	}
	return m
}

// filmsMissed says a Release found under another year was judged while films
// could not be looked up.
func filmsMissed(all []found, films map[string]filmLookup) bool {
	if !slices.ContainsFunc(all, func(f found) bool { return f.item.OtherYear }) {
		return false
	}
	for _, l := range films {
		if l.err != nil {
			return true
		}
	}
	return false
}
