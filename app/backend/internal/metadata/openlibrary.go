package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

// OpenLibrary public addresses and environment override for tests.
const (
	OpenLibraryBase   = "https://openlibrary.org"
	OpenLibraryCovers = "https://covers.openlibrary.org"
	EnvOpenLibraryURL = "HOLYARRS_OPENLIBRARY_URL"
)

// Open Library specific book lookup errors.
var (
	// ErrBookSeriesUnavailable says the active book source does not provide
	// structured book series catalogs (Open Library has no series endpoint).
	ErrBookSeriesUnavailable = errors.New("book series lists are not available from Open Library")
	// ErrAmbiguousBook says a lookup (such as an ISBN) matched more than one
	// distinct book, so nothing was guessed.
	ErrAmbiguousBook = errors.New("more than one book matched this identifier")
)

var (
	olWorkID    = regexp.MustCompile(`^OL[1-9][0-9]*W$`)
	olAuthorID  = regexp.MustCompile(`^OL[1-9][0-9]*A$`)
	olEditionID = regexp.MustCompile(`^OL[1-9][0-9]*M$`)
	olCoverID   = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
)

// IsOpenLibraryWorkID reports whether id is an Open Library work key (OL...W).
func IsOpenLibraryWorkID(id string) bool { return olWorkID.MatchString(id) }

// IsOpenLibraryAuthorID reports whether id is an Open Library author key (OL...A).
func IsOpenLibraryAuthorID(id string) bool { return olAuthorID.MatchString(id) }

// IsOpenLibraryEditionID reports whether id is an Open Library edition key (OL...M).
func IsOpenLibraryEditionID(id string) bool { return olEditionID.MatchString(id) }

// IsOpenLibraryID reports whether id is any Open Library key (work, author or edition).
func IsOpenLibraryID(id string) bool {
	return olWorkID.MatchString(id) || olAuthorID.MatchString(id) || olEditionID.MatchString(id)
}

// OpenLibrary reads book and author details directly from Open Library for
// Your own keys mode. No API key is needed; a polite User-Agent and a shared
// rate limiter keep requests well within Open Library's public guidelines, and
// whole answers are kept on disk in lookup_cache.
type OpenLibrary struct {
	BaseURL   string // default OpenLibraryBase
	CoversURL string // default OpenLibraryCovers (or BaseURL when BaseURL is a stand-in)
	HTTP      *http.Client
	UserAgent string
	Limiter   *Limiter
	Store     *database.Store

	limOnce sync.Once
	defLim  *Limiter
}

// SourceKind names this book metadata source.
func (*OpenLibrary) SourceKind() string { return OpenLibrarySource }

func (o *OpenLibrary) base() string {
	if s := strings.TrimRight(strings.TrimSpace(o.BaseURL), "/"); s != "" {
		return s
	}
	return OpenLibraryBase
}

// CoversBase returns the cover host base URL (OpenLibraryCovers by default,
// or BaseURL when pointing at a test stand-in without a separate CoversURL).
func (o *OpenLibrary) CoversBase() string {
	if s := strings.TrimRight(strings.TrimSpace(o.CoversURL), "/"); s != "" {
		return s
	}
	if b := o.base(); b != OpenLibraryBase {
		return b
	}
	return OpenLibraryCovers
}

func (o *OpenLibrary) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return http.DefaultClient
}

func (o *OpenLibrary) userAgent() string {
	if s := strings.TrimSpace(o.UserAgent); s != "" {
		return s
	}
	return UserAgentFor("")
}

func (o *OpenLibrary) limiter() *Limiter {
	if o.Limiter != nil {
		return o.Limiter
	}
	if o.base() != OpenLibraryBase {
		return nil // local test stand-in: no artificial sleep unless explicitly configured
	}
	o.limOnce.Do(func() {
		o.defLim = &Limiter{Every: time.Second}
	})
	return o.defLim
}

const openLibraryMaxBody = 4 << 20

func (o *OpenLibrary) cachePrefix() string {
	if b := o.base(); b != OpenLibraryBase {
		return "ol|" + b + "|"
	}
	return "ol|"
}

func (o *OpenLibrary) get(ctx context.Context, path string, q url.Values, dst any) error {
	base := o.base()
	op, err := outbound.Begin(ctx, outbound.Target{Kind: "metadata_openlibrary", Identity: []string{base, o.userAgent()}})
	if err != nil {
		return unreached(err)
	}
	outcome := outbound.Canceled
	defer func() { op.Finish(outcome) }()
	if lim := o.limiter(); lim != nil {
		if err := lim.Wait(ctx); err != nil {
			return err
		}
	}
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	rctx, cancel := op.AttemptContext(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", o.userAgent())
	cl := *o.client()
	cl.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if len(via) > 0 && req.URL.Scheme != via[0].URL.Scheme {
			return errors.New("redirect changed scheme")
		}
		return sameHost(req, via)
	}
	resp, err := cl.Do(req)
	if err != nil {
		if !errors.Is(err, ErrSourceOff) {
			outcome = outbound.HTTPOutcome(0, err, ctx)
		}
		return unreached(err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
		outcome = outbound.Success
	case http.StatusNotFound, http.StatusGone:
		outcome = outbound.Success
		return ErrNotFound
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		outcome = outbound.HTTPOutcome(resp.StatusCode, nil, ctx)
		if lim := o.limiter(); lim != nil {
			lim.Hold(parseRetryAfter(resp.Header.Get("Retry-After")))
		}
		return ErrServiceUnavailable
	default:
		outcome = outbound.HTTPOutcome(resp.StatusCode, nil, ctx)
		if resp.StatusCode >= 500 {
			return ErrServiceUnavailable
		}
		return ErrServiceInvalid
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, openLibraryMaxBody+1))
	if err != nil {
		outcome = outbound.HTTPOutcome(resp.StatusCode, err, ctx)
		return ErrServiceUnavailable
	}
	if len(body) > openLibraryMaxBody {
		return ErrServiceInvalid
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("openlibrary: odd answer: %w", ErrServiceInvalid)
	}
	return nil
}

func parseRetryAfter(raw string) time.Duration {
	const def, minHold, maxHold = 15 * time.Second, 5 * time.Second, 120 * time.Second
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		d := time.Duration(secs) * time.Second
		return min(max(d, minHold), maxHold)
	}
	if at, err := http.ParseTime(raw); err == nil {
		d := time.Until(at)
		return min(max(d, minHold), maxHold)
	}
	return def
}

// Search finds books on Open Library by words, author or ISBN.
func (o *OpenLibrary) Search(ctx context.Context, find BookQuery) (BookPage, error) {
	q := url.Values{
		"fields": {"key,title,subtitle,author_key,author_name,first_publish_year,cover_i,isbn,language,edition_count"},
		"limit":  {strconv.Itoa(bookSearchRows)},
		"page":   {strconv.Itoa(max(find.Page, 1))},
	}
	switch {
	case find.ISBN != "":
		isbn := CleanISBN(find.ISBN)
		if isbn == "" {
			return BookPage{}, ErrNotFound
		}
		q.Set("isbn", isbn)
	case find.ASIN != "":
		// Open Library search does not index ASINs reliably.
		return BookPage{Page: max(find.Page, 1), Books: []BookRow{}}, nil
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
	var raw olSearchResponse
	if err := o.get(ctx, "/search.json", q, &raw); err != nil {
		return BookPage{}, err
	}
	page := max(find.Page, 1)
	total := max(raw.NumFound, 0)
	totalPages := 0
	if total > 0 {
		totalPages = (total + bookSearchRows - 1) / bookSearchRows
	}
	rows := make([]BookRow, 0, min(len(raw.Docs), bookSearchRows))
	seen := map[string]bool{}
	for _, doc := range raw.Docs {
		row, ok := doc.toBookRow()
		if !ok || seen[row.ID] {
			continue
		}
		seen[row.ID] = true
		rows = append(rows, row)
		if len(rows) >= bookSearchRows {
			break
		}
	}
	return BookPage{Page: page, TotalPages: totalPages, TotalResults: total, Books: rows}, nil
}

// SearchAuthors finds authors by name on Open Library.
func (o *OpenLibrary) SearchAuthors(ctx context.Context, name string) ([]BookAuthorRow, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 256 {
		return nil, ErrServiceInvalid
	}
	q := url.Values{"q": {name}, "limit": {strconv.Itoa(bookSearchRows)}}
	var raw olAuthorSearchResponse
	if err := o.get(ctx, "/search/authors.json", q, &raw); err != nil {
		return nil, err
	}
	out := make([]BookAuthorRow, 0, min(len(raw.Docs), bookSearchRows))
	seen := map[string]bool{}
	for _, d := range raw.Docs {
		id := cleanOLKey(d.Key, "/authors/")
		nm := bookName(d.Name)
		if !olAuthorID.MatchString(id) || nm == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, BookAuthorRow{ID: id, Name: nm, BookCount: max(d.WorkCount, 0)})
		if len(out) >= bookSearchRows {
			break
		}
	}
	return out, nil
}

// Book reads one work by its Open Library work id (OL...W) together with up
// to 50 editions and its authors' names.
func (o *OpenLibrary) Book(ctx context.Context, id, lang string) (Book, error) {
	id = strings.TrimSpace(id)
	if !olWorkID.MatchString(id) {
		return Book{}, ErrNotFound
	}
	return keptBooks(ctx, o.Store, o.cachePrefix()+"book|"+id+"|"+bookLanguageCode(lang), func(ctx context.Context) (Book, error) {
		return o.fetchBook(ctx, id, lang)
	})
}

func (o *OpenLibrary) fetchBook(ctx context.Context, id, lang string) (Book, error) {
	var work olWork
	if err := o.get(ctx, "/works/"+id+".json", nil, &work); err != nil {
		return Book{}, err
	}
	workID := cleanOLKey(work.Key, "/works/")
	if !olWorkID.MatchString(workID) {
		workID = id
	}
	title := bookName(work.Title)
	if title == "" {
		return Book{}, ErrServiceInvalid
	}
	var edResp olEditionsResponse
	if err := o.get(ctx, "/works/"+workID+"/editions.json", url.Values{"limit": {"50"}}, &edResp); err != nil && !errors.Is(err, ErrNotFound) {
		return Book{}, err
	}
	authors := make([]BookAuthorName, 0, min(len(work.Authors), 5))
	seenAuthors := map[string]bool{}
	for _, ref := range work.Authors {
		aid := cleanOLKey(ref.Author.Key, "/authors/")
		if !olAuthorID.MatchString(aid) || seenAuthors[aid] {
			continue
		}
		seenAuthors[aid] = true
		name, err := o.authorName(ctx, aid)
		if err == nil && name != "" {
			authors = append(authors, BookAuthorName{ID: aid, Name: name})
		}
		if len(authors) >= 5 {
			break
		}
	}
	b := buildOpenLibraryBook(workID, work, edResp.Entries, authors, lang)
	if workID != id && !slices.Contains(b.MergedFrom, id) {
		b.MergedFrom = append(b.MergedFrom, id)
	}
	if !b.clean() {
		return Book{}, ErrServiceInvalid
	}
	b.Source = OpenLibrarySource
	return b, nil
}

func (o *OpenLibrary) authorName(ctx context.Context, id string) (string, error) {
	return keptBooks(ctx, o.Store, o.cachePrefix()+"author_name|"+id, func(ctx context.Context) (string, error) {
		var a olAuthor
		if err := o.get(ctx, "/authors/"+id+".json", nil, &a); err != nil {
			return "", err
		}
		return bookName(a.Name), nil
	})
}

// BookBy looks up a book on Open Library by openlibrary id (work or edition)
// or by ISBN. Goodreads and ASIN have no direct Open Library endpoint and
// return ErrNotFound without guessing.
func (o *OpenLibrary) BookBy(ctx context.Context, site, value, lang string) (Book, error) {
	site = strings.ToLower(strings.TrimSpace(site))
	value = strings.TrimSpace(value)
	switch site {
	case "openlibrary":
		if olWorkID.MatchString(value) {
			return o.Book(ctx, value, lang)
		}
		if olEditionID.MatchString(value) {
			return o.bookFromEditionPath(ctx, "/books/"+value+".json", "", lang)
		}
		return Book{}, ErrNotFound
	case "isbn":
		isbn := CleanISBN(value)
		if isbn == "" {
			return Book{}, ErrNotFound
		}
		return o.bookFromEditionPath(ctx, "/isbn/"+isbn+".json", isbn, lang)
	default:
		return Book{}, ErrNotFound
	}
}

func (o *OpenLibrary) bookFromEditionPath(ctx context.Context, path, isbn, lang string) (Book, error) {
	var ed olEdition
	if err := o.get(ctx, path, nil, &ed); err != nil {
		return Book{}, err
	}
	workIDs := make([]string, 0, len(ed.Works))
	for _, w := range ed.Works {
		wid := cleanOLKey(w.Key, "/works/")
		if olWorkID.MatchString(wid) && !slices.Contains(workIDs, wid) {
			workIDs = append(workIDs, wid)
		}
	}
	switch len(workIDs) {
	case 0:
		return Book{}, ErrNotFound
	case 1:
	default:
		return Book{}, ErrAmbiguousBook
	}
	b, err := o.Book(ctx, workIDs[0], lang)
	if err != nil {
		return Book{}, err
	}
	// Ensure the matched edition (and ISBN if looked up by ISBN) is attached even
	// when the work has more than 50 editions or the work-editions entry lacked it.
	b = attachMatchedEdition(b, ed, isbn)
	return b, nil
}

// Author reads one Open Library author and a page of their works.
func (o *OpenLibrary) Author(ctx context.Context, id string, page int) (BookAuthor, error) {
	id = strings.TrimSpace(id)
	if !olAuthorID.MatchString(id) {
		return BookAuthor{}, ErrNotFound
	}
	page = max(page, 1)
	key := o.cachePrefix() + "author|" + id + "|" + strconv.Itoa(page)
	return keptBooks(ctx, o.Store, key, func(ctx context.Context) (BookAuthor, error) {
		var raw olAuthor
		if err := o.get(ctx, "/authors/"+id+".json", nil, &raw); err != nil {
			return BookAuthor{}, err
		}
		aid := cleanOLKey(raw.Key, "/authors/")
		if !olAuthorID.MatchString(aid) {
			aid = id
		}
		name := bookName(raw.Name)
		if name == "" {
			return BookAuthor{}, ErrServiceInvalid
		}
		const pageSize = 50
		q := url.Values{
			"limit":  {strconv.Itoa(pageSize)},
			"offset": {strconv.Itoa((page - 1) * pageSize)},
		}
		var works olAuthorWorksResponse
		if err := o.get(ctx, "/authors/"+aid+"/works.json", q, &works); err != nil && !errors.Is(err, ErrNotFound) {
			return BookAuthor{}, err
		}
		rows := make([]BookRow, 0, len(works.Entries))
		seen := map[string]bool{}
		for _, w := range works.Entries {
			wid := cleanOLKey(w.Key, "/works/")
			title := bookName(w.Title)
			if !olWorkID.MatchString(wid) || title == "" || seen[wid] {
				continue
			}
			seen[wid] = true
			rows = append(rows, BookRow{
				ID:             wid,
				Source:         OpenLibrarySource,
				Title:          title,
				Subtitle:       bookName(w.Subtitle),
				Authors:        []BookAuthorName{{ID: aid, Name: name}},
				FirstPublished: parseOpenLibraryDate(w.FirstPublishDate),
				Cover:          olCoverRecord(w.Covers),
			})
		}
		total := max(works.Size, len(rows))
		totalPages := 0
		if total > 0 {
			totalPages = (total + pageSize - 1) / pageSize
		}
		out := BookAuthor{
			ID:         aid,
			Source:     OpenLibrarySource,
			Name:       name,
			OtherNames: bookNames(raw.AlternateNames),
			Overview:   bookText(raw.Bio.text(), bookTextMax),
			Born:       parseOpenLibraryDate(raw.BirthDate),
			Died:       parseOpenLibraryDate(raw.DeathDate),
			IDs:        map[string]string{"openlibrary": aid},
			Photo:      olCoverRecord(raw.Photos),
			BookPage: BookPage{
				Page:         page,
				TotalPages:   totalPages,
				TotalResults: total,
				Books:        rows,
			},
			BooksComplete: false,
		}
		if aid != id {
			out.MergedFrom = []string{id}
		}
		return out, nil
	})
}

// Series always returns ErrBookSeriesUnavailable because Open Library has no
// structured book series catalog.
func (*OpenLibrary) Series(context.Context, string) (BookSeries, error) {
	return BookSeries{}, ErrBookSeriesUnavailable
}

// Cover builds the Open Library cover image URL for book, or "" when none.
func (o *OpenLibrary) Cover(book Book) string {
	if book.Cover == nil || !olCoverID.MatchString(book.Cover.V) {
		return ""
	}
	return o.CoversBase() + "/b/id/" + book.Cover.V + "-L.jpg?default=false"
}

// Photo builds the Open Library author photo URL for a, or "" when none.
func (o *OpenLibrary) Photo(a BookAuthor) string {
	if a.Photo == nil || !olCoverID.MatchString(a.Photo.V) {
		return ""
	}
	return o.CoversBase() + "/a/id/" + a.Photo.V + "-M.jpg?default=false"
}

// OpenLibraryCoverURL builds the validated cover URL for an artwork route
// request (/api/v1/artwork/openlibrary/{kind}/{id}), where kind is "b" (book)
// or "a" (author) and id is a positive integer cover id.
func OpenLibraryCoverURL(base, kind, id string) (string, bool) {
	if base == "" {
		base = OpenLibraryCovers
	}
	base = strings.TrimRight(base, "/")
	if !olCoverID.MatchString(id) {
		return "", false
	}
	switch kind {
	case "b":
		return base + "/b/id/" + id + "-L.jpg?default=false", true
	case "a":
		return base + "/a/id/" + id + "-M.jpg?default=false", true
	default:
		return "", false
	}
}
