package sources

import (
	"errors"
	"slices"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// ErrMoreCategories refuses a list of extra categories a site could not be asked for.
var ErrMoreCategories = errors.New("more_categories takes up to 50 category numbers from 1 to 999999 each for movie and tv")

// categoriesOf are the categories a Source is asked for one kind: the ones it
// lists (or the standard ones), then the ones a person added. The added ones
// are kept apart, so a sync that rewrites the site's list never drops them.
func categoriesOf(src domain.Source, kind string) []int {
	base := src.Categories[kind]
	if len(base) == 0 {
		base = DefaultCategories[kind]
	}
	var more []int
	if m := src.Limits.MoreCategories; m != nil {
		more = map[string][]int{"movie": m.Movie, "tv": m.TV}[kind]
	}
	return joinCategories(base, more)
}

// joinCategories puts lists together, each number once and in the order met.
func joinCategories(lists ...[]int) []int {
	var out []int
	for _, l := range lists {
		for _, c := range l {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// feedCategories are the categories one feed read asks for: it serves movies,
// shows and albums together.
func feedCategories(src domain.Source, shows, music bool) []int {
	cats := movieFeedCategories(src)
	if shows && handlesTV(src) {
		cats = joinCategories(cats, tvCategories(src))
	}
	if music && handlesMusic(src) {
		cats = joinCategories(cats, musicCategories(src))
	}
	return cats
}

// setMoreCategories checks the extra categories in l. A body without them
// keeps the stored ones; an empty list clears them. Only Torznab and Newznab
// are asked by number, so any other format has none.
func setMoreCategories(l *domain.SourceLimits, src *domain.Source) error {
	if src.Format != "torznab" && src.Format != "newznab" {
		l.MoreCategories = nil
		return nil
	}
	if l.MoreCategories == nil {
		l.MoreCategories = src.Limits.MoreCategories
		return nil
	}
	m := domain.SourceMoreCategories{Movie: joinCategories(l.MoreCategories.Movie), TV: joinCategories(l.MoreCategories.TV)}
	for _, cats := range [][]int{m.Movie, m.TV} {
		if len(cats) > 50 || slices.ContainsFunc(cats, func(c int) bool { return c < 1 || c > 999999 }) {
			return ErrMoreCategories
		}
	}
	l.MoreCategories = nil
	if len(m.Movie)+len(m.TV) > 0 {
		l.MoreCategories = &m
	}
	return nil
}
