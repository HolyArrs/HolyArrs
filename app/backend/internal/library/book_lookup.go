package library

import (
	"context"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// BookFound is a book a person looked up.
type BookFound struct {
	AdoptMatch
	Subtitle     string             `json:"subtitle,omitempty"`
	Editions     []AdoptBookEdition `json:"editions,omitempty"` // when it was asked for by its id
	Authors      []string           `json:"-"`
	HasEbook     bool               `json:"-"`
	HasAudiobook bool               `json:"-"`
	Adult        bool               `json:"-"`
}

// LookupBooks finds books by title and author, by an ISBN, or the one with an
// id such as "holyarrs:<id>", with what it is in the Library already.
func (s *Service) LookupBooks(ctx context.Context, term string) ([]BookFound, error) {
	p, err := s.books()
	if err != nil {
		return nil, err
	}
	out := []BookFound{}
	site, _, _ := strings.Cut(term, ":")
	if site = strings.ToLower(strings.TrimSpace(site)); site == mediafiles.BookIDKey || slices.Contains(metadata.BookBySites, site) {
		b, err := lookupBook(ctx, p, term)
		if err != nil {
			return nil, err
		}
		authors := authorNames(b)
		var hasEbook, hasAudio bool
		for _, ed := range b.Editions {
			if ed.Format == mediafiles.BookEbook {
				hasEbook = true
			} else if ed.Format == mediafiles.BookAudiobook {
				hasAudio = true
			}
		}
		f := BookFound{
			AdoptMatch:   bookMatch(b.ID, b.Title, authors, b.FirstPublished, 1),
			Subtitle:     b.Subtitle,
			Editions:     bookEditions(b),
			Authors:      authors,
			HasEbook:     hasEbook,
			HasAudiobook: hasAudio,
			Adult:        b.Adult,
		}
		f.Poster = coverLink(p.Cover(b))
		f.TitleID, err = mediafiles.BookByIDs(ctx, s.Store.Read(), 0, append([]string{b.ID}, b.MergedFrom...), b.IDs)
		return append(out, f), err
	}
	q := metadata.BookQuery{Text: term, Language: bookLanguage}
	if n := strings.NewReplacer("-", "", " ", "").Replace(term); isISBN(n) {
		q = metadata.BookQuery{ISBN: n, Language: bookLanguage}
	}
	page, err := p.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, r := range page.Books {
		authors := rowAuthors(r.Authors)
		f := BookFound{
			AdoptMatch:   bookMatch(r.ID, r.Title, authors, r.FirstPublished, 0),
			Subtitle:     r.Subtitle,
			Authors:      authors,
			HasEbook:     r.HasEbook,
			HasAudiobook: r.HasAudiobook,
			Adult:        r.Adult,
		}
		f.Poster = coverLink(p.Cover(metadata.Book{ID: r.ID, Cover: r.Cover}))
		if f.TitleID, err = mediafiles.BookByIDs(ctx, s.Store.Read(), 0, []string{r.ID}, nil); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// isISBN says n has the form of an ISBN: 13 digits from 978 or 979, or 10 with
// an X for the last.
func isISBN(n string) bool {
	digits := strings.Trim(n, "0123456789") == ""
	return len(n) == 13 && digits && (strings.HasPrefix(n, "978") || strings.HasPrefix(n, "979")) ||
		len(n) == 10 && strings.Trim(n[:9], "0123456789") == "" && strings.Trim(n[9:], "0123456789xX") == ""
}
