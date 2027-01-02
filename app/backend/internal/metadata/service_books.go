package metadata

import (
	"context"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Books, their authors and the series they belong to, read from the metadata
// server under /metadata/v1/books/. This file and the books stand-in of the
// browser tests are the only places that know the routes and field names.
// The answers are plain JSON, like the newer music routes.
//
// An answer without its id or name is refused whole (ErrServiceInvalid). A
// bad row is left out and an odd value is cleared, and a list that lost a row
// is no longer called complete, so nothing is ever removed because of it.

// What an edition is. A printed one is there only so its ISBN finds the book.
const (
	BookEbook     = "ebook"
	BookAudiobook = "audiobook"
	BookPrint     = "print"
)

// Book metadata sources. Empty Source on a Book/BookRow/BookAuthor/BookSeries
// means HolyArrsBookSource.
const (
	HolyArrsBookSource = "holyarrs"
	OpenLibrarySource  = "openlibrary"
)

// BookSourceKind normalises a book source name to HolyArrsBookSource or
// OpenLibrarySource.
func BookSourceKind(source string) string {
	if source == OpenLibrarySource {
		return OpenLibrarySource
	}
	return HolyArrsBookSource
}

// How an audiobook was made. Empty means it is not stated.
const (
	BookOneReader  = "one_reader"
	BookFullCast   = "full_cast"
	BookDramatized = "dramatized"
)

// Limits on what one answer may hold; the rest is left out.
const (
	bookNameMax     = 500
	bookTextMax     = 20000
	bookListMax     = 50
	bookEditionsMax = 200
	bookRowsMax     = 500
	bookPageRows    = 100
	bookSearchRows  = 20
)

// BookAuthorName is an author as a book names one.
type BookAuthorName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// BookPlace is a book's place in a series. Position is as written (1, 1.5,
// 1-3) and Sort orders it, nil when the book has no number.
type BookPlace struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Position string   `json:"position,omitempty"`
	Sort     *float64 `json:"position_sort,omitempty"`
	// Main is the one series to use in names.
	Main bool `json:"main,omitempty"`
}

// BookRow is a book as every list shows it: search, an author, a series.
type BookRow struct {
	ID             string           `json:"id"`
	Source         string           `json:"source,omitempty"`
	Title          string           `json:"title"`
	Subtitle       string           `json:"subtitle,omitempty"`
	Authors        []BookAuthorName `json:"authors"`
	Series         []BookPlace      `json:"series,omitempty"`
	Language       string           `json:"language,omitempty"`
	FirstPublished string           `json:"first_published,omitempty"` // a year, a month or a day
	Cover          *PictureRecord   `json:"cover,omitempty"`
	Adult          bool             `json:"adult,omitempty"`
	HasEbook       bool             `json:"has_ebook,omitempty"`
	HasAudiobook   bool             `json:"has_audiobook,omitempty"`
	// MatchedEdition is the edition an ISBN or ASIN search found.
	MatchedEdition string `json:"matched_edition,omitempty"`
}

// BookPage is one page of books.
type BookPage struct {
	Page         int       `json:"page"`
	TotalPages   int       `json:"total_pages"`
	TotalResults int       `json:"total_results"`
	Books        []BookRow `json:"books"`
}

// BookEdition is one published edition in one format; for an audiobook that
// is one narration. Published is its own release date: the two forms of a
// book often come out on different days. Empty means no date is known.
type BookEdition struct {
	ID        string   `json:"id"`
	Format    string   `json:"format"`
	Title     string   `json:"title"`
	Language  string   `json:"language,omitempty"`
	Publisher string   `json:"publisher,omitempty"`
	Published string   `json:"published,omitempty"` // a year, a month or a day
	ISBNs     []string `json:"isbns,omitempty"`
	// ASINs are all of this edition's: another region or a reissue has its own.
	ASINs     []string `json:"asins,omitempty"`
	Pages     int      `json:"pages,omitempty"`
	Narrators []string `json:"narrators,omitempty"`
	LengthMS  int      `json:"length_ms,omitempty"`
	// Abridged is nil when it is not stated, which does not mean unabridged.
	Abridged   *bool          `json:"abridged,omitempty"`
	Production string         `json:"production,omitempty"`
	Cover      *PictureRecord `json:"cover,omitempty"`
}

// BookRating is the readers' rating.
type BookRating struct {
	Value float64 `json:"value"`
	Max   float64 `json:"max"`
	Votes int64   `json:"votes"`
}

// Book is one book with its editions.
type Book struct {
	ID     string `json:"id"`
	Source string `json:"source,omitempty"`
	// MergedFrom are older ids of the same book, and holds the id asked for
	// when that is no longer the book's id.
	MergedFrom     []string          `json:"merged_from,omitempty"`
	Title          string            `json:"title"`
	Subtitle       string            `json:"subtitle,omitempty"`
	OtherNames     []string          `json:"other_names,omitempty"`
	Overview       string            `json:"overview,omitempty"`
	Language       string            `json:"language,omitempty"` // the language it was written in
	FirstPublished string            `json:"first_published,omitempty"`
	Authors        []BookAuthorName  `json:"authors"` // in the order on the cover
	Series         []BookPlace       `json:"series,omitempty"`
	Genres         []string          `json:"genres,omitempty"`
	Adult          bool              `json:"adult,omitempty"`
	IDs            map[string]string `json:"ids,omitempty"` // other sites' ids, by site
	Cover          *PictureRecord    `json:"cover,omitempty"`
	Rating         *BookRating       `json:"rating,omitempty"`
	// PreferredEbook and PreferredAudiobook are the editions to show for each
	// form in the language asked for.
	PreferredEbook     string        `json:"preferred_ebook,omitempty"`
	PreferredAudiobook string        `json:"preferred_audiobook,omitempty"`
	Editions           []BookEdition `json:"editions"`
	// EditionsComplete: Editions is every edition the server knows. While it
	// is false an edition that is missing here may still exist.
	EditionsComplete bool `json:"editions_complete"`
}

// BookAuthorRow is an author in a name search.
type BookAuthorRow struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Photo     *PictureRecord `json:"photo,omitempty"`
	BookCount int            `json:"book_count,omitempty"`
}

// BookSeriesRow is one of an author's series.
type BookSeriesRow struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	BookCount int    `json:"book_count,omitempty"`
}

// BookAuthor is one author with a page of the books.
type BookAuthor struct {
	ID         string            `json:"id"`
	Source     string            `json:"source,omitempty"`
	MergedFrom []string          `json:"merged_from,omitempty"`
	Name       string            `json:"name"`
	SortName   string            `json:"sort_name,omitempty"`
	OtherNames []string          `json:"other_names,omitempty"`
	Overview   string            `json:"overview,omitempty"`
	Born       string            `json:"born,omitempty"`
	Died       string            `json:"died,omitempty"`
	IDs        map[string]string `json:"ids,omitempty"`
	Photo      *PictureRecord    `json:"photo,omitempty"`
	Series     []BookSeriesRow   `json:"series,omitempty"`
	BookPage
	// BooksComplete: the pages together are every book the server knows.
	BooksComplete bool `json:"books_complete"`
}

// BookSeries is one series with its books in order.
type BookSeries struct {
	ID         string            `json:"id"`
	Source     string            `json:"source,omitempty"`
	MergedFrom []string          `json:"merged_from,omitempty"`
	Name       string            `json:"name"`
	Overview   string            `json:"overview,omitempty"`
	IDs        map[string]string `json:"ids,omitempty"`
	Authors    []BookAuthorName  `json:"authors,omitempty"`
	Books      []BookRow         `json:"books"`
	// BooksComplete: Books is every book the server knows in the series.
	BooksComplete bool `json:"books_complete"`
}

// BookQuery is what to search for: words, or one ISBN or ASIN. Author narrows
// the words down and Language is the asker's.
type BookQuery struct {
	Text, Author, ISBN, ASIN, Language string
	Page                               int
}

// bookAnswer is what every answer carries beside its own fields.
type bookAnswer struct {
	SchemaVersion int `json:"schema_version"`
}

func (a bookAnswer) ok() bool { return a.SchemaVersion == 1 }

// SearchBooks finds books by words, ISBN or ASIN.
func (s *Service) SearchBooks(ctx context.Context, find BookQuery) (BookPage, error) {
	q := bookLanguage(find.Language)
	switch {
	case find.ISBN != "":
		isbn := CleanISBN(find.ISBN)
		if isbn == "" {
			return BookPage{}, ErrNotFound
		}
		q.Set("isbn", isbn)
	case find.ASIN != "":
		if !bookASIN.MatchString(find.ASIN) {
			return BookPage{}, ErrNotFound
		}
		q.Set("asin", find.ASIN)
	default:
		text, author := strings.TrimSpace(find.Text), strings.TrimSpace(find.Author)
		if text == "" || len(text) > 256 || len(author) > 256 {
			return BookPage{}, ErrServiceInvalid
		}
		q.Set("q", text)
		if author != "" {
			q.Set("author", author)
		}
	}
	bookPageQuery(q, find.Page, bookSearchRows)
	var out struct {
		bookAnswer
		BookPage
	}
	if err := s.musicGet(ctx, "/metadata/v1/books/search", q, &out); err != nil {
		return BookPage{}, err
	}
	if !out.ok() || !out.clean(find.Page, bookSearchRows) {
		return BookPage{}, ErrServiceInvalid
	}
	return out.BookPage, nil
}

// Book reads one book by id. When the id was merged into another book the
// answer has the new id, and the one asked for in MergedFrom.
func (s *Service) Book(ctx context.Context, id, lang string) (Book, error) {
	if !ValidBookID(id) {
		return Book{}, ErrNotFound
	}
	b, err := s.book(ctx, "/metadata/v1/books/"+id, lang)
	if err == nil && !answersFor(id, b.ID, b.MergedFrom) {
		return Book{}, ErrServiceInvalid
	}
	return b, err
}

// BookBySites are the ids of other sites a book can be asked by.
var BookBySites = []string{"isbn", "asin", "openlibrary", "goodreads"}

// BookBy reads one book by an ISBN, an ASIN or another site's id, as a
// file's tags and other apps have it.
func (s *Service) BookBy(ctx context.Context, site, value, lang string) (Book, error) {
	switch site {
	case "isbn":
		value = CleanISBN(value)
	case "asin":
		if !bookASIN.MatchString(value) {
			value = ""
		}
	default:
		if !slices.Contains(BookBySites, site) || !bookSiteID.MatchString(value) {
			value = ""
		}
	}
	if value == "" {
		return Book{}, ErrNotFound
	}
	return s.book(ctx, "/metadata/v1/books/by/"+site+"/"+value, lang)
}

func (s *Service) book(ctx context.Context, path, lang string) (Book, error) {
	var out struct {
		bookAnswer
		Book
	}
	if err := s.musicGet(ctx, path, bookLanguage(lang), &out); err != nil {
		return Book{}, err
	}
	if !out.ok() || !out.Book.clean() {
		return Book{}, ErrServiceInvalid
	}
	return out.Book, nil
}

// SearchBookAuthors finds authors by name.
func (s *Service) SearchBookAuthors(ctx context.Context, name string) ([]BookAuthorRow, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 256 {
		return nil, ErrServiceInvalid
	}
	var out struct {
		bookAnswer
		Authors []BookAuthorRow `json:"authors"`
	}
	if err := s.musicGet(ctx, "/metadata/v1/books/authors/search", url.Values{"q": {name}}, &out); err != nil {
		return nil, err
	}
	if !out.ok() || out.Authors == nil {
		return nil, ErrServiceInvalid
	}
	rows, _ := bookRows(out.Authors, bookSearchRows, func(a *BookAuthorRow) (string, bool) {
		a.Name, a.Photo, a.BookCount = bookName(a.Name), a.Photo.clean(), max(a.BookCount, 0)
		return a.ID, ValidBookID(a.ID) && a.Name != ""
	})
	return rows, nil
}

// BookAuthor reads one author with one page of the books, from page 1.
func (s *Service) BookAuthor(ctx context.Context, id string, page int) (BookAuthor, error) {
	if !ValidBookID(id) {
		return BookAuthor{}, ErrNotFound
	}
	q := url.Values{}
	bookPageQuery(q, page, bookPageRows)
	var out struct {
		bookAnswer
		BookAuthor
	}
	if err := s.musicGet(ctx, "/metadata/v1/books/authors/"+id, q, &out); err != nil {
		return BookAuthor{}, err
	}
	a := out.BookAuthor
	sent := len(a.Books)
	a.MergedFrom = bookIDs(a.MergedFrom)
	a.Name, a.SortName, a.OtherNames = bookName(a.Name), bookName(a.SortName), bookNames(a.OtherNames)
	if !out.ok() || !answersFor(id, a.ID, a.MergedFrom) || a.Name == "" || !a.BookPage.clean(page, bookPageRows) {
		return BookAuthor{}, ErrServiceInvalid
	}
	a.Overview, a.Born, a.Died = bookText(a.Overview, bookTextMax), bookDate(a.Born), bookDate(a.Died)
	a.IDs, a.Photo = bookSiteIDs(a.IDs), a.Photo.clean()
	a.Series, _ = bookRows(a.Series, bookPageRows, func(r *BookSeriesRow) (string, bool) {
		r.Name, r.BookCount = bookName(r.Name), max(r.BookCount, 0)
		return r.ID, ValidBookID(r.ID) && r.Name != ""
	})
	a.BooksComplete = a.BooksComplete && len(a.Books) == sent
	return a, nil
}

// BookSeries reads one series with its books in order.
func (s *Service) BookSeries(ctx context.Context, id string) (BookSeries, error) {
	if !ValidBookID(id) {
		return BookSeries{}, ErrNotFound
	}
	var out struct {
		bookAnswer
		BookSeries
	}
	if err := s.musicGet(ctx, "/metadata/v1/books/series/"+id, url.Values{}, &out); err != nil {
		return BookSeries{}, err
	}
	r := out.BookSeries
	r.MergedFrom, r.Name = bookIDs(r.MergedFrom), bookName(r.Name)
	if !out.ok() || !answersFor(id, r.ID, r.MergedFrom) || r.Name == "" || r.Books == nil {
		return BookSeries{}, ErrServiceInvalid
	}
	r.Overview, r.IDs, r.Authors = bookText(r.Overview, bookTextMax), bookSiteIDs(r.IDs), bookAuthorNames(r.Authors)
	whole := false
	r.Books, whole = bookRows(r.Books, bookRowsMax, (*BookRow).clean)
	r.BooksComplete = r.BooksComplete && whole
	return r, nil
}

// Kinds of stored book pictures. An edition's cover is its own: an
// audiobook's is square, an ebook's is tall.
const (
	BookCoverPicture    = "book"
	EditionCoverPicture = "book-edition"
	AuthorPicture       = "author"
)

// BookPicture is the address of a stored picture at width 250, 500 or 1000,
// for the artwork cache; "" when there is none.
func (s *Service) BookPicture(kind, id string, p *PictureRecord, width int) string {
	if p = p.clean(); p == nil || !ValidBookID(id) {
		return ""
	}
	return s.ownPicture(s.base + "/metadata/v1/img/" + kind + "/" + id + "/" + strconv.Itoa(width) + ".webp?v=" + p.V)
}

var (
	bookID     = regexp.MustCompile(`^[A-Za-z0-9-]{1,40}$`)
	bookASIN   = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	bookSite   = regexp.MustCompile(`^[a-z]{2,20}$`)
	bookSiteID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	bookLang   = regexp.MustCompile(`^[A-Za-z]{2,3}(?:-[A-Za-z0-9]{2,8}){0,3}$`)
	bookDates  = []string{"2006-01-02", "2006-01", "2006"}
)

// ValidBookID says id can be a book's, an author's, an edition's or a series'
// id. The server makes them and nothing else may be read from one. "search"
// is a route.
func ValidBookID(id string) bool { return bookID.MatchString(id) && id != "search" }

// CleanISBN is an ISBN of 10 or 13 characters without its dashes, or "" when
// the check digit says it is not one.
func CleanISBN(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s))
	if len(s) != 10 && len(s) != 13 {
		return ""
	}
	sum := 0
	for i := range len(s) {
		d := int(s[i] - '0')
		if len(s) == 10 && i == 9 && s[i] == 'X' {
			d = 10
		} else if s[i] < '0' || s[i] > '9' {
			return ""
		}
		switch {
		case len(s) == 10:
			sum += d * (10 - i)
		case i%2 == 1:
			sum += d * 3
		default:
			sum += d
		}
	}
	if len(s) == 10 && sum%11 != 0 || len(s) == 13 && sum%10 != 0 {
		return ""
	}
	return s
}

// answersFor says an answer with id got is for the id asked.
func answersFor(asked, got string, merged []string) bool {
	return ValidBookID(got) && (got == asked || slices.Contains(merged, asked))
}

func bookLanguage(lang string) url.Values {
	q := url.Values{}
	if bookLang.MatchString(lang) {
		q.Set("lang", lang)
	}
	return q
}

func bookPageQuery(q url.Values, page, limit int) {
	q.Set("page", strconv.Itoa(max(page, 1)))
	q.Set("limit", strconv.Itoa(limit))
}

// clean checks a page against the one asked for and cleans its rows.
func (p *BookPage) clean(asked, limit int) bool {
	if p.Books == nil || p.Page != max(asked, 1) || p.TotalPages < 0 || p.TotalResults < 0 {
		return false
	}
	p.Books, _ = bookRows(p.Books, limit, (*BookRow).clean)
	return true
}

func (r *BookRow) clean() (string, bool) {
	r.Title, r.Subtitle = bookName(r.Title), bookName(r.Subtitle)
	r.Authors, r.Series = bookAuthorNames(r.Authors), bookPlaces(r.Series)
	r.Language, r.FirstPublished, r.Cover = bookLanguageCode(r.Language), bookDate(r.FirstPublished), r.Cover.clean()
	if !ValidBookID(r.MatchedEdition) {
		r.MatchedEdition = ""
	}
	return r.ID, ValidBookID(r.ID) && r.Title != ""
}

func (b *Book) clean() bool {
	b.Title = bookName(b.Title)
	if !ValidBookID(b.ID) || b.Title == "" || b.Editions == nil {
		return false
	}
	b.MergedFrom, b.Subtitle, b.OtherNames = bookIDs(b.MergedFrom), bookName(b.Subtitle), bookNames(b.OtherNames)
	b.Overview, b.Language, b.FirstPublished = bookText(b.Overview, bookTextMax), bookLanguageCode(b.Language), bookDate(b.FirstPublished)
	b.Authors, b.Series, b.Genres = bookAuthorNames(b.Authors), bookPlaces(b.Series), bookNames(b.Genres)
	b.IDs, b.Cover = bookSiteIDs(b.IDs), b.Cover.clean()
	if r := b.Rating; r != nil && (r.Max <= 0 || r.Value <= 0 || r.Value > r.Max || r.Votes < 0) {
		b.Rating = nil
	}
	whole := false
	b.Editions, whole = bookRows(b.Editions, bookEditionsMax, func(e *BookEdition) (string, bool) {
		e.clean(b.Title)
		return e.ID, ValidBookID(e.ID) && (e.Format == BookEbook || e.Format == BookAudiobook || e.Format == BookPrint)
	})
	b.EditionsComplete = b.EditionsComplete && whole
	b.PreferredEbook, b.PreferredAudiobook = b.preferred(b.PreferredEbook, BookEbook), b.preferred(b.PreferredAudiobook, BookAudiobook)
	return true
}

// preferred keeps id when it is one of the book's editions in format.
func (b *Book) preferred(id, format string) string {
	if slices.ContainsFunc(b.Editions, func(e BookEdition) bool { return e.ID == id && e.Format == format }) {
		return id
	}
	return ""
}

func (e *BookEdition) clean(title string) {
	if e.Title = bookName(e.Title); e.Title == "" {
		e.Title = title
	}
	e.Language, e.Publisher, e.Published = bookLanguageCode(e.Language), bookName(e.Publisher), bookDate(e.Published)
	e.ISBNs = bookTexts(e.ISBNs, CleanISBN)
	e.ASINs = bookTexts(e.ASINs, bookASIN.FindString)
	e.Narrators, e.Cover = bookNames(e.Narrators), e.Cover.clean()
	if e.Production != BookOneReader && e.Production != BookFullCast && e.Production != BookDramatized {
		e.Production = ""
	}
	if e.Pages < 0 || e.Pages > 100_000 {
		e.Pages = 0
	}
	// Longer than a thousand hours is not a length.
	if e.LengthMS < 0 || int64(e.LengthMS) > (1000*time.Hour).Milliseconds() {
		e.LengthMS = 0
	}
}

// bookRows keeps the rows keep accepts, one for each id and at most limit;
// whole says none was left out.
func bookRows[T any](in []T, limit int, keep func(*T) (id string, ok bool)) (out []T, whole bool) {
	out, seen := make([]T, 0, min(len(in), limit)), map[string]bool{}
	for i := range in {
		id, ok := keep(&in[i])
		if ok && !seen[id] && len(out) < limit {
			seen[id] = true
			out = append(out, in[i])
		}
	}
	return out, len(out) == len(in)
}

func bookAuthorNames(in []BookAuthorName) []BookAuthorName {
	out, _ := bookRows(in, bookListMax, func(a *BookAuthorName) (string, bool) {
		a.Name = bookName(a.Name)
		return a.ID, ValidBookID(a.ID) && a.Name != ""
	})
	return out
}

// bookPlaces cleans a book's series and leaves at most one of them main.
func bookPlaces(in []BookPlace) []BookPlace {
	main := false
	out, _ := bookRows(in, bookListMax, func(p *BookPlace) (string, bool) {
		p.Name, p.Position = bookName(p.Name), bookText(p.Position, 20)
		if p.Sort != nil && math.Abs(*p.Sort) > 100_000 {
			p.Sort = nil
		}
		ok := ValidBookID(p.ID) && p.Name != ""
		p.Main = p.Main && ok && !main
		main = main || p.Main
		return p.ID, ok
	})
	return out
}

func bookIDs(in []string) []string {
	var out []string
	for _, id := range in {
		if ValidBookID(id) && len(out) < bookRowsMax {
			out = append(out, id)
		}
	}
	return out
}

func bookSiteIDs(in map[string]string) map[string]string {
	out := map[string]string{}
	for site, id := range in {
		if bookSite.MatchString(site) && bookSiteID.MatchString(id) && len(in) <= bookListMax {
			out[site] = id
		}
	}
	return out
}

func bookNames(in []string) []string { return bookTexts(in, bookName) }

// bookTexts cleans each text and leaves out empty ones, repeats and all past
// the limit.
func bookTexts(in []string, clean func(string) string) []string {
	var out []string
	for _, v := range in {
		if v = clean(v); v != "" && !slices.Contains(out, v) && len(out) < bookListMax {
			out = append(out, v)
		}
	}
	return out
}

// bookName is a name on one line.
func bookName(s string) string { return strings.Join(strings.Fields(bookText(s, bookNameMax)), " ") }

// bookText drops control characters except line breaks, and all past limit.
func bookText(s string, limit int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > limit {
		s = strings.TrimSpace(string(r[:limit]))
	}
	return s
}

func bookLanguageCode(s string) string {
	if !bookLang.MatchString(s) {
		return ""
	}
	return s
}

// bookDate keeps a real year, month or day and clears anything else.
func bookDate(s string) string {
	for _, layout := range bookDates {
		if len(s) == len(layout) {
			if _, err := time.Parse(layout, s); err == nil {
				return s
			}
		}
	}
	return ""
}
