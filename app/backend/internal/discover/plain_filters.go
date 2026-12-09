package discover

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	engine "github.com/HolyArrs/holyarrs/app/backend/internal/suggest"
)

// Search's filters (#1222): years, a lowest score and kinds of titles left
// out. The words fill them ("80s horror rated 7+ no anime") and the Filters
// sheet sets them as year_from, year_to, min_rating, without and kind; a
// value the sheet sends wins over the words. Titles outside the Library come
// from TMDB discover with the same filters, cached like Browse.

// leftOutKinds are the values without may hold.
var leftOutKinds = map[string]bool{"animation": true, "anime": true, "kids": true}

// ratedVotes is the fewest votes a title needs to count for a lowest score,
// so a title with a handful of perfect votes does not top the list.
const ratedVotes = 50

// WithFilters lays the sheet's filters in v over q. Values out of range are
// ignored.
func WithFilters(q PlainQuery, v url.Values) PlainQuery {
	set := false
	if n, err := strconv.Atoi(v.Get("year_from")); err == nil && n >= minYear && n <= maxYear {
		q.YearFrom, set = n, true
	}
	if n, err := strconv.Atoi(v.Get("year_to")); err == nil && n >= minYear && n <= maxYear {
		q.YearTo, set = n, true
	}
	if q.YearFrom != 0 && q.YearTo != 0 && q.YearFrom > q.YearTo {
		q.YearFrom, q.YearTo = q.YearTo, q.YearFrom
	}
	if n, err := strconv.ParseFloat(v.Get("min_rating"), 64); err == nil && n >= 1 && n <= 10 {
		q.MinRating, set = n, true
	}
	if w := v.Get("without"); w != "" {
		for _, x := range strings.Split(w, ",") {
			if x = strings.ToLower(strings.TrimSpace(x)); leftOutKinds[x] {
				q.addWithout(x)
				set = true
			}
		}
	}
	if k := v.Get("kind"); k == "movie" || k == "show" {
		q.Kind, set = k, true
	}
	if set && q.Plain {
		// A plain name with filters: the name stays, the filters apply.
		q.Plain = false
	}
	return q
}

// Filtered reports whether q holds a filter that needs no name.
func (q PlainQuery) Filtered() bool {
	return q.YearFrom != 0 || q.YearTo != 0 || q.MinRating > 0 || len(q.Without) > 0 || len(q.Genres) > 0
}

// scoreFits: score reaches min (no min: every score fits).
func scoreFits(min, score float64) bool {
	return min <= 0 || score >= min
}

// libraryScore is a Library title's score out of 10: IMDb's when known,
// else the metadata score; 0 when neither is.
func libraryScore(t mediafiles.Title) float64 {
	if t.IMDbRating != nil && *t.IMDbRating > 0 {
		return *t.IMDbRating
	}
	if t.Score != nil {
		return *t.Score
	}
	return 0
}

// leftOutBy reports whether a title with these genres and original language
// is left out by without. Anime is animation first made in Japanese.
func leftOutBy(without, genres []string, lang string) bool {
	has := func(g string) bool {
		for _, x := range genres {
			if strings.EqualFold(x, g) {
				return true
			}
		}
		return false
	}
	for _, w := range without {
		switch w {
		case "animation":
			if has("Animation") {
				return true
			}
		case "anime":
			if has("Animation") && lang == "ja" {
				return true
			}
		case "kids":
			if has("Family") || has("Kids") {
				return true
			}
		}
	}
	return false
}

// discoverRequest is the TMDB discover list for q and one kind.
func discoverRequest(q PlainQuery, kind string) engine.Request {
	r := engine.Request{List: "discover", Kind: kind, MinVotes: 20}
	var ids []string
	for _, g := range q.Genres {
		if kind == "show" && showGenres[g] != "" {
			g = showGenres[g]
		}
		for id, name := range engine.Genres[kind] {
			if name == g {
				ids = append(ids, strconv.Itoa(id))
			}
		}
	}
	r.Genres = strings.Join(ids, "|")
	var out []string
	for _, w := range q.Without {
		switch w {
		case "animation":
			out = append(out, "16")
		case "kids":
			out = append(out, "10751")
			if kind == "show" {
				out = append(out, "10762")
			}
		}
	}
	r.Without = strings.Join(out, ",")
	if q.YearFrom != 0 {
		r.From = fmt.Sprintf("%04d-01-01", q.YearFrom)
	}
	if q.YearTo != 0 {
		r.To = fmt.Sprintf("%04d-12-31", q.YearTo)
	}
	if q.MinRating > 0 {
		r.MinVote, r.MinVotes = q.MinRating, ratedVotes
	}
	return r
}

// seriesTries is how many search rows are looked up for their film series.
const seriesTries = 3

// seriesOf lists the movies of the film series of the first movie named
// name that belongs to one, oldest first; none when it has no series.
func (h *Handlers) seriesOf(ctx context.Context, r *http.Request, name string) ([]metadata.DiscoverItem, error) {
	ms, err := h.Metadata.Search(ctx, name, 0)
	if err != nil {
		return nil, err
	}
	ms = h.KidMovies(ctx, h.KidMax(r), ms)
	lister, _ := metadata.ExploreListerFor(ctx, h.Metadata)
	cl, ok := lister.(metadata.CollectionLister)
	if !ok {
		return nil, nil
	}
	for i, m := range ms {
		if i == seriesTries {
			break
		}
		id := m.IDs["tmdb"]
		if id == "" {
			continue
		}
		col := m.Collection
		if col == nil && !m.CollectionKnown {
			full, err := h.Metadata.Movie(ctx, "tmdb:"+id)
			if err != nil {
				return nil, err
			}
			col = full.Collection
		}
		if col == nil || col.ID == "" {
			continue
		}
		return cl.CollectionParts(ctx, col.ID)
	}
	return nil, nil
}
