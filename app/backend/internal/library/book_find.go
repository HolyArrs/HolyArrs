package library

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// bookFinder looks books up for one scan. Each question is asked once however
// many folders lead to it, and an author's name is asked for with the title,
// so a Library of thousands of books costs about one search and one read each.
type bookFinder struct {
	source   BookSource
	searches map[metadata.BookQuery][]metadata.BookRow
	byID     map[string]*metadata.Book
}

func newBookFinder(p BookSource) *bookFinder {
	return &bookFinder{source: p, searches: map[metadata.BookQuery][]metadata.BookRow{}, byID: map[string]*metadata.Book{}}
}

func (f *bookFinder) search(ctx context.Context, q metadata.BookQuery) ([]metadata.BookRow, error) {
	if rows, ok := f.searches[q]; ok {
		return rows, nil
	}
	page, err := mbRetry(ctx, func(ctx context.Context) (metadata.BookPage, error) { return f.source.Search(ctx, q) })
	if err != nil && !errors.Is(err, metadata.ErrNotFound) {
		return nil, err
	}
	f.searches[q] = page.Books
	return page.Books, nil
}

// ask reads a book once by key; nil when nobody knows it.
func (f *bookFinder) ask(ctx context.Context, key string, get func(context.Context) (metadata.Book, error)) (*metadata.Book, error) {
	if b, ok := f.byID[key]; ok {
		return b, nil
	}
	b, err := mbRetry(ctx, get)
	if errors.Is(err, metadata.ErrNotFound) {
		f.byID[key] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f.byID[key], f.byID[b.ID] = &b, &b
	return &b, nil
}

func (f *bookFinder) book(ctx context.Context, id string) (*metadata.Book, error) {
	return f.ask(ctx, id, func(ctx context.Context) (metadata.Book, error) { return f.source.Book(ctx, id, bookLanguage) })
}

// foundBook is a book the files can be.
type foundBook struct {
	row  metadata.BookRow
	book *metadata.Book // its details, for the best ones
	bookFit
	id    bool // an ISBN or ASIN in the files is one of its editions'
	cover string
}

// bookQueries are the searches worth asking, the narrowest first: the title
// with the author's last name, the title alone, then the series.
func (c bookClues) bookQueries() []metadata.BookQuery {
	var out []metadata.BookQuery
	add := func(text, author string) {
		q := metadata.BookQuery{Text: text, Author: author, Language: bookLanguage}
		if text != "" && len(text) <= 200 && !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	author := ""
	for _, a := range c.authors {
		if w := strings.Fields(strings.TrimSpace(strings.Split(a, ",")[0])); author == "" && len(w) > 0 {
			author = w[len(w)-1] // "Ellwood, Mara" and "Mara Ellwood" both give Ellwood
		}
	}
	titles := c.titles[:min(len(c.titles), 3)]
	if author != "" {
		for _, t := range titles {
			add(importer.ShortBookTitle(t), author)
		}
	}
	for _, t := range titles {
		add(importer.ShortBookTitle(t), "")
	}
	for _, s := range c.series[:min(len(c.series), 1)] {
		add(importer.ShortBookTitle(s.Value), author)
	}
	return out
}

// find lists the books the clues can mean, the best first. It stops at the
// first search that gives one with the right title and author.
func (f *bookFinder) find(ctx context.Context, c bookClues) ([]foundBook, error) {
	var out []foundBook
	add := func(row metadata.BookRow, id bool) {
		if at := slices.IndexFunc(out, func(o foundBook) bool { return o.row.ID == row.ID }); at >= 0 {
			out[at].id = out[at].id || id
			return
		}
		fit := c.fitBook([]string{row.Title}, row.Subtitle, rowAuthors(row.Authors), row.Series)
		if fit.fit != importer.BookNoFit || id {
			out = append(out, foundBook{row: row, bookFit: fit, id: id})
		}
	}
	found := func() bool {
		return slices.ContainsFunc(out, func(b foundBook) bool { return b.sure() })
	}
	for _, q := range c.bookQueries() {
		rows, err := f.search(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			add(r, false)
		}
		if found() {
			break
		}
	}
	if !found() {
		// Ids find a book its title does not, and are the last to ask by.
		for _, q := range idQueries(c) {
			rows, err := f.search(ctx, q)
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				add(r, true)
			}
		}
	}
	best := func(a, b foundBook) int {
		switch {
		case a.sure() != b.sure() && a.sure(), a.score > b.score:
			return -1
		case a.sure() != b.sure(), a.score < b.score:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, best)
	out = out[:min(len(out), 5)]
	for i := range out {
		if i > 0 && (i > 2 || out[i].score < out[0].score) {
			break // only what is as good as the first is read too
		}
		b, err := f.book(ctx, out[i].row.ID)
		if err != nil {
			return nil, err
		}
		if b == nil {
			continue
		}
		out[i].book, out[i].cover = b, f.source.Cover(*b)
		out[i].bookFit = c.readBy(b.Editions).fitBook(bookNames(*b), b.Subtitle, authorNames(*b), b.Series)
		out[i].id = out[i].id || slices.ContainsFunc(b.Editions, func(e metadata.BookEdition) bool {
			return slices.ContainsFunc(e.ISBNs, func(v string) bool { return slices.Contains(c.isbns, v) }) ||
				slices.ContainsFunc(e.ASINs, func(v string) bool { return slices.Contains(c.asins, v) })
		})
	}
	slices.SortStableFunc(out, best)
	return out, nil
}

func idQueries(c bookClues) (out []metadata.BookQuery) {
	for _, v := range c.isbns[:min(len(c.isbns), 2)] {
		out = append(out, metadata.BookQuery{ISBN: v, Language: bookLanguage})
	}
	for _, v := range c.asins[:min(len(c.asins), 2)] {
		out = append(out, metadata.BookQuery{ASIN: v, Language: bookLanguage})
	}
	return out
}

func rowAuthors(as []metadata.BookAuthorName) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.Name
	}
	return out
}

// bookNames are the names a book goes by, its title first.
func bookNames(b metadata.Book) []string {
	out := []string{b.Title}
	for _, n := range b.OtherNames {
		out = addNew(out, n)
	}
	for _, e := range b.Editions {
		out = addNew(out, e.Title)
	}
	return out
}

// bookMatch is a found book as the import page shows it.
func bookMatch(id, title string, authors []string, first string, score float64) AdoptMatch {
	return bookMatchFor("", id, title, authors, first, score)
}

func bookMatchFor(source, id, title string, authors []string, first string, score float64) AdoptMatch {
	m := AdoptMatch{ID: mediafiles.BookQualifiedID(source, id), Name: title, Score: score, Disambiguation: strings.Join(authors, ", ")}
	if d := musicDate(first); d != nil {
		m.Year = d.Year()
	}
	return m
}

func (b foundBook) match() AdoptMatch {
	if b.book != nil {
		m := bookMatchFor(b.book.Source, b.book.ID, b.book.Title, authorNames(*b.book), b.book.FirstPublished, b.score)
		m.Poster = CoverLink(b.cover)
		return m
	}
	return bookMatchFor(b.row.Source, b.row.ID, b.row.Title, rowAuthors(b.row.Authors), b.row.FirstPublished, b.score)
}

// CoverLink turns a metadata cover address (HolyArrs server or Open Library)
// into this app's artwork cache route, so the browser never calls external
// picture hosts directly.
func CoverLink(u string) string {
	if strings.HasPrefix(u, "/api/v1/artwork/") {
		return u
	}
	if _, rest, ok := strings.Cut(u, "/metadata/v1/img/"); ok {
		return "/api/v1/artwork/img/" + rest
	}
	// Open Library cover URL: .../b/id/<num>-L.jpg?default=false or .../a/id/<num>-M.jpg?default=false
	for _, kind := range []string{"b", "a"} {
		if _, rest, ok := strings.Cut(u, "/"+kind+"/id/"); ok {
			num, _, ok2 := strings.Cut(rest, "-")
			if ok2 {
				if _, valid := metadata.OpenLibraryCoverURL(metadata.OpenLibraryCovers, kind, num); valid {
					return "/api/v1/artwork/openlibrary/" + kind + "/" + num
				}
			}
		}
	}
	return ""
}

func coverLink(u string) string { return CoverLink(u) }
