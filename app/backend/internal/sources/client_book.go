package sources

import (
	"net/url"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// DefaultBookCategories maps each book form to its standard Torznab and
// Newznab category number: 7020 for Books/EBook, 3030 for Audio/Audiobook.
var DefaultBookCategories = map[string][]int{
	mediafiles.BookEbook:     {7020},
	mediafiles.BookAudiobook: {3030},
}

func allowedSourceKinds() []string {
	if !startup.FeatureOn(startup.Books) {
		return AllKinds
	}
	return []string{"movie", "tv", "music", "book"}
}

func defaultSourceCategories() map[string][]int {
	out := make(map[string][]int, len(DefaultCategories)+2)
	for k, v := range DefaultCategories {
		out[k] = slices.Clone(v)
	}
	if startup.FeatureOn(startup.Books) {
		for k, v := range DefaultBookCategories {
			out[k] = slices.Clone(v)
		}
	}
	return out
}

// filterSourceViewBooks hides book kinds and categories from the API while the
// books switch is off; stored rows stay intact.
func filterSourceViewBooks(v *SourceView) {
	if startup.FeatureOn(startup.Books) {
		return
	}
	if len(v.Kinds) > 0 {
		v.Kinds = slices.DeleteFunc(slices.Clone(v.Kinds), func(k string) bool { return k == "book" })
	}
	if len(v.Categories) > 0 {
		clean := make(map[string][]int, len(v.Categories))
		for k, cs := range v.Categories {
			if k == "book" || k == mediafiles.BookEbook || k == mediafiles.BookAudiobook {
				continue
			}
			clean[k] = cs
		}
		v.Categories = clean
	}
}

// handlesBooks reports whether the Source takes book searches. A Source with
// no kinds takes all.
func handlesBooks(src domain.Source) bool {
	return len(src.Kinds) == 0 || slices.Contains(src.Kinds, "book")
}

// bookCategories returns the Source's categories for a book form ("ebook" or
// "audiobook"), or both when format is empty. Never returns movie or music
// top-level categories.
func bookCategories(src domain.Source, format string) []int {
	switch format {
	case mediafiles.BookEbook:
		if c := src.Categories[mediafiles.BookEbook]; len(c) > 0 {
			return c
		}
		if c := filterBookCats(src.Categories["book"], false); len(c) > 0 {
			return c
		}
		return DefaultBookCategories[mediafiles.BookEbook]
	case mediafiles.BookAudiobook:
		if c := src.Categories[mediafiles.BookAudiobook]; len(c) > 0 {
			return c
		}
		if c := filterBookCats(src.Categories["book"], true); len(c) > 0 {
			return c
		}
		return DefaultBookCategories[mediafiles.BookAudiobook]
	default:
		out := append(slices.Clone(bookCategories(src, mediafiles.BookEbook)), bookCategories(src, mediafiles.BookAudiobook)...)
		return out
	}
}

func filterBookCats(cats []int, audio bool) []int {
	var out []int
	for _, c := range cats {
		isAudio := c == 3030
		isEbook := c >= 7000 && c < 8000
		if audio && isAudio || !audio && isEbook {
			out = append(out, c)
		}
	}
	return out
}

// bookSearchValues builds a Torznab/Newznab query for a book search, preferring
// t=book with ISBN (when supported and withIDs is true) or author and title,
// and falling back to t=search with words.
func bookSearchValues(q Query, caps Caps, withIDs bool) (url.Values, bool, error) {
	v := url.Values{}
	ids := false
	title := strings.TrimSpace(q.Title)
	author := strings.TrimSpace(q.Author)
	isbn := strings.TrimSpace(q.ISBN)
	switch {
	case caps.BookSearch && !(q.byName && caps.Search):
		v.Set("t", "book")
		if withIDs && isbn != "" && caps.Supports("book", "isbn") {
			v.Set("isbn", isbn)
			ids = true
		} else {
			named := false
			if author != "" && caps.Supports("book", "author") {
				v.Set("author", author)
				named = true
			}
			if title != "" && caps.Supports("book", "title") {
				v.Set("title", title)
				named = true
			} else if named && title != "" {
				v.Set("q", title)
			}
			if !named {
				if words := strings.TrimSpace(author + " " + title); words != "" {
					v.Set("q", words)
				}
			}
		}
	case caps.Search:
		v.Set("t", "search")
		if words := strings.TrimSpace(author + " " + title); words != "" {
			v.Set("q", words)
		}
	default:
		return nil, false, &Error{Kind: KindBroken, Msg: "the Source offers no book search"}
	}
	if !ids && strings.TrimSpace(v.Get("q")) == "" && v.Get("author") == "" && v.Get("title") == "" {
		return nil, false, ErrNothingToSearch
	}
	return v, ids, nil
}
