package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

func openLibraryStandIn(t *testing.T, hits *atomic.Int32, extra func(w http.ResponseWriter, r *http.Request) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		if extra != nil && extra(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search.json":
			_, _ = w.Write([]byte(`{
				"numFound": 2,
				"docs": [
					{
						"key": "/works/OL900011W",
						"title": "The Salt Lantern",
						"subtitle": "Book One of the Tideglass",
						"author_key": ["OL900002A"],
						"author_name": ["Mara Quinn"],
						"first_publish_year": 2024,
						"cover_i": 1234567,
						"language": ["eng"]
					},
					{
						"key": "/works/OL900099W",
						"title": "Harbor Ledger",
						"author_key": ["OL900002A"],
						"author_name": ["Mara Quinn"],
						"first_publish_year": 2025,
						"cover_i": -1,
						"language": ["fra"]
					}
				]
			}`))
		case "/search/authors.json":
			_, _ = w.Write([]byte(`{"docs":[{"key":"OL900002A","name":"Mara Quinn","work_count":4}]}`))
		case "/works/OL900011W.json":
			_, _ = w.Write([]byte(`{
				"key": "/works/OL900011W",
				"title": "The Salt Lantern",
				"subtitle": "Book One of the Tideglass",
				"description": {"type": "/type/text", "value": "A lighthouse keeper traces old tide charts across the northern shoals."},
				"first_publish_date": "May 14, 2024",
				"subjects": ["Fantasy", "Maritime", "Accessible book", "nyt:bestseller"],
				"covers": [-1, 1234567],
				"authors": [{"author": {"key": "/authors/OL900002A"}}]
			}`))
		case "/works/OL900011W/editions.json":
			_, _ = w.Write([]byte(`{
				"entries": [
					{
						"key": "/books/OL50001M",
						"title": "The Salt Lantern",
						"publishers": ["Shoal Press"],
						"publish_date": "May 14, 2024",
						"physical_format": "Hardcover",
						"isbn_13": ["9780001100015"],
						"isbn_10": ["0001100012"],
						"number_of_pages": 384,
						"languages": [{"key": "/languages/eng"}],
						"identifiers": {"goodreads": ["gr-salt-1"], "amazon": ["B0SALT0001"]}
					},
					{
						"key": "/books/OL50002M",
						"title": "The Salt Lantern",
						"publishers": ["Shoal Digital"],
						"publish_date": "2024-05-14",
						"physical_format": "ebook",
						"isbn_13": ["9780001100022"],
						"languages": [{"key": "/languages/eng"}]
					},
					{
						"key": "/books/OL50003M",
						"title": "The Salt Lantern (Unabridged)",
						"publishers": ["Shoal Audio"],
						"publish_date": "June 2024",
						"physical_format": "Audio CD",
						"isbn_13": ["9780001100039"],
						"languages": [{"key": "/languages/eng"}],
						"contributors": [{"role": "Narrator", "name": "Hanna Reyes"}]
					}
				]
			}`))
		case "/isbn/9780001100015.json":
			http.Redirect(w, r, "/books/OL50001M.json", http.StatusFound)
		case "/books/OL50001M.json":
			_, _ = w.Write([]byte(`{
				"key": "/books/OL50001M",
				"title": "The Salt Lantern",
				"isbn_13": ["9780001100015"],
				"works": [{"key": "/works/OL900011W"}]
			}`))
		case "/isbn/9780001100046.json":
			// Ambiguous ISBN linked to two distinct works.
			_, _ = w.Write([]byte(`{
				"key": "/books/OL50009M",
				"title": "Dual Work",
				"isbn_13": ["9780001100046"],
				"works": [{"key": "/works/OL900011W"}, {"key": "/works/OL900099W"}]
			}`))
		case "/authors/OL900002A.json":
			_, _ = w.Write([]byte(`{
				"key": "/authors/OL900002A",
				"name": "Mara Quinn",
				"bio": "Author of maritime fantasy novels.",
				"alternate_names": ["M. Quinn"],
				"birth_date": "1982",
				"photos": [7654321]
			}`))
		case "/authors/OL900002A/works.json":
			_, _ = w.Write([]byte(`{
				"size": 2,
				"entries": [
					{"key": "/works/OL900011W", "title": "The Salt Lantern", "first_publish_date": "2024", "covers": [1234567]},
					{"key": "/works/OL900099W", "title": "Harbor Ledger", "first_publish_date": "2025"}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOpenLibrarySearchBookAuthorAndCovers(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	var hits atomic.Int32
	var seenUA string
	srv := openLibraryStandIn(t, &hits, func(w http.ResponseWriter, r *http.Request) bool {
		if seenUA == "" {
			seenUA = r.Header.Get("User-Agent")
		}
		return false
	})

	ol := &OpenLibrary{BaseURL: srv.URL, Store: st, UserAgent: UserAgentFor("1.2.3")}
	ctx := context.Background()

	page, err := ol.Search(ctx, BookQuery{Text: "salt lantern"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seenUA, "HolyArrs/1.2.3") {
		t.Fatalf("missing polite User-Agent: %q", seenUA)
	}
	if page.TotalResults != 2 || len(page.Books) != 2 {
		t.Fatalf("search page: %+v", page)
	}
	if page.Books[0].ID != "OL900011W" || page.Books[0].Source != OpenLibrarySource || page.Books[0].Cover == nil || page.Books[0].Cover.V != "1234567" {
		t.Fatalf("first row: %+v", page.Books[0])
	}
	if page.Books[1].Cover != nil || page.Books[1].Language != "fr" {
		t.Fatalf("second row should drop negative cover id and map lang: %+v", page.Books[1])
	}

	b, err := ol.Book(ctx, "OL900011W", "en")
	if err != nil {
		t.Fatal(err)
	}
	if b.Source != OpenLibrarySource || b.ID != "OL900011W" || b.EditionsComplete {
		t.Fatalf("book header: %+v", b)
	}
	if b.FirstPublished != "2024-05-14" || b.IDs["openlibrary"] != "OL900011W" || b.IDs["goodreads"] != "gr-salt-1" {
		t.Fatalf("book dates/ids: %q %+v", b.FirstPublished, b.IDs)
	}
	if len(b.Authors) != 1 || b.Authors[0].ID != "OL900002A" || b.Authors[0].Name != "Mara Quinn" {
		t.Fatalf("book authors: %+v", b.Authors)
	}
	if len(b.Genres) != 2 || !slices.Contains(b.Genres, "Fantasy") || slices.Contains(b.Genres, "Accessible book") {
		t.Fatalf("genres not cleaned: %+v", b.Genres)
	}
	if len(b.Editions) != 3 {
		t.Fatalf("want 3 editions (print+ebook+audiobook), got %+v", b.Editions)
	}
	if b.PreferredEbook != "OL50002M" || b.PreferredAudiobook != "OL50003M" {
		t.Fatalf("preferred: ebook=%q audio=%q", b.PreferredEbook, b.PreferredAudiobook)
	}
	if got := ol.Cover(b); got != srv.URL+"/b/id/1234567-L.jpg?default=false" {
		t.Fatalf("cover URL: %q", got)
	}

	// Second read hits disk cache (no new HTTP requests).
	before := hits.Load()
	if again, err := ol.Book(ctx, "OL900011W", "en"); err != nil || again.Title != b.Title || hits.Load() != before {
		t.Fatalf("cache miss: %v hits %d -> %d", err, before, hits.Load())
	}

	// ISBN lookup follows redirect and resolves the work.
	byISBN, err := ol.BookBy(ctx, "isbn", "978-0-00-110001-5", "en")
	if err != nil || byISBN.ID != "OL900011W" {
		t.Fatalf("BookBy isbn: %+v err=%v", byISBN, err)
	}
	// Ambiguous ISBN refuses to guess.
	if _, err := ol.BookBy(ctx, "isbn", "9780001100046", "en"); !errors.Is(err, ErrAmbiguousBook) {
		t.Fatalf("ambiguous isbn: got %v, want ErrAmbiguousBook", err)
	}
	// Invalid IDs are rejected without contacting Open Library.
	before = hits.Load()
	if _, err := ol.Book(ctx, "bk-salt-lantern", "en"); !errors.Is(err, ErrNotFound) || hits.Load() != before {
		t.Fatalf("non-OLID should fail locally: err=%v hits %d->%d", err, before, hits.Load())
	}

	// Author works and photo.
	au, err := ol.Author(ctx, "OL900002A", 1)
	if err != nil {
		t.Fatal(err)
	}
	if au.Name != "Mara Quinn" || len(au.Books) != 2 || au.BooksComplete || ol.Photo(au) != srv.URL+"/a/id/7654321-M.jpg?default=false" {
		t.Fatalf("author: %+v photo=%q", au, ol.Photo(au))
	}

	// Series reports ErrBookSeriesUnavailable cleanly.
	if _, err := ol.Series(ctx, "se-tide"); !errors.Is(err, ErrBookSeriesUnavailable) {
		t.Fatalf("series: got %v, want ErrBookSeriesUnavailable", err)
	}
}

func TestOpenLibraryRateLimitBackoff(t *testing.T) {
	var hold time.Duration
	lim := &Limiter{
		Every: time.Millisecond,
		Now:   func() time.Time { return time.Unix(1000, 0) },
		SleepUntil: func(_ context.Context, at time.Time) error {
			hold = at.Sub(time.Unix(1000, 0))
			return nil
		},
	}
	srv := openLibraryStandIn(t, nil, func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Retry-After", "12")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	ol := &OpenLibrary{BaseURL: srv.URL, Limiter: lim}
	if _, err := ol.Search(context.Background(), BookQuery{Text: "tide"}); !errors.Is(err, ErrServiceUnavailable) {
		t.Fatalf("429: got %v, want ErrServiceUnavailable", err)
	}
	// Next call observes the Retry-After hold.
	_ = lim.Wait(context.Background())
	if hold != 12*time.Second {
		t.Fatalf("expected 12s hold from Retry-After, got %v", hold)
	}
}

func TestModeBooksRouting(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", startup.Books)
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	var serverHits, olHits atomic.Int32
	bookJSON := bookFixture(t, "book")
	srv := testService(t, func(w http.ResponseWriter, r *http.Request) {
		serverHits.Add(1)
		_, _ = w.Write([]byte(bookJSON))
	})
	olSrv := openLibraryStandIn(t, &olHits, nil)

	modes := NewModes(func(string) string { return "" })
	mb := ModeBooks{
		Modes:  modes,
		Server: Books{Service: srv, Store: st},
		Direct: &OpenLibrary{BaseURL: olSrv.URL, Store: st},
	}
	ctx := context.Background()

	// ModeServer -> HolyArrs server only.
	if mb.SourceKind() != HolyArrsBookSource {
		t.Fatalf("ModeServer kind=%q", mb.SourceKind())
	}
	if b, err := mb.Book(ctx, "bk-salt-lantern", "en"); err != nil || b.ID != "bk-salt-lantern" || olHits.Load() != 0 {
		t.Fatalf("ModeServer: %+v err=%v olHits=%d", b, err, olHits.Load())
	}

	// ModeOwn (books extra unticked) -> Open Library only, zero HolyArrs calls.
	if err := modes.Set(ModeOwn); err != nil {
		t.Fatal(err)
	}
	sBefore := serverHits.Load()
	if mb.SourceKind() != OpenLibrarySource {
		t.Fatalf("ModeOwn kind=%q", mb.SourceKind())
	}
	if b, err := mb.Book(ctx, "OL900011W", "en"); err != nil || b.ID != "OL900011W" || serverHits.Load() != sBefore || olHits.Load() == 0 {
		t.Fatalf("ModeOwn: %+v err=%v serverHits=%d->%d olHits=%d", b, err, sBefore, serverHits.Load(), olHits.Load())
	}

	// ModeOwn with books extra ticked -> HolyArrs server again.
	if err := modes.SetExtras([]string{BooksExtra}); err != nil {
		t.Fatal(err)
	}
	olBefore := olHits.Load()
	if mb.SourceKind() != HolyArrsBookSource {
		t.Fatalf("ModeOwn+books kind=%q", mb.SourceKind())
	}
	if b, err := mb.Book(NoCache(ctx), "bk-salt-lantern", "en"); err != nil || b.ID != "bk-salt-lantern" || olHits.Load() != olBefore {
		t.Fatalf("ModeOwn+books: %+v err=%v olHits=%d->%d", b, err, olBefore, olHits.Load())
	}

	// ModeOff -> ErrSourceOff.
	if err := modes.Set(ModeOff); err != nil {
		t.Fatal(err)
	}
	if mb.SourceKind() != "" {
		t.Fatalf("ModeOff kind=%q", mb.SourceKind())
	}
	if _, err := mb.Search(ctx, BookQuery{Text: "salt"}); !errors.Is(err, ErrSourceOff) {
		t.Fatalf("ModeOff: got %v, want ErrSourceOff", err)
	}

	// Books switch off -> ModeBooks returns ErrSourceOff, ExtraList hides books,
	// and SaveExtras preserves a previously saved books extra in the DB.
	if err := modes.Set(ModeOwn); err != nil {
		t.Fatal(err)
	}
	if err := SaveExtras(ctx, st, []string{"wiki", BooksExtra}, database.System); err != nil {
		t.Fatal(err)
	}
	_ = modes.SetExtras([]string{"wiki", BooksExtra})
	t.Setenv("HOLYARRS_FLAGS", "")
	if mb.SourceKind() != "" {
		t.Fatalf("books off kind=%q", mb.SourceKind())
	}
	if slices.Contains(modes.ExtraList(), BooksExtra) {
		t.Fatalf("ExtraList leaked books while off: %v", modes.ExtraList())
	}
	if err := SaveExtras(ctx, st, []string{"anime"}, database.System); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLYARRS_FLAGS", startup.Books)
	reloaded := NewModes(func(string) string { return "" })
	reloaded.LoadMode(ctx, st.Read())
	if !slices.Contains(reloaded.ExtraList(), BooksExtra) || !slices.Contains(reloaded.ExtraList(), "anime") {
		t.Fatalf("SaveExtras while books off dropped saved books extra: %v", reloaded.ExtraList())
	}
}

func TestOpenLibraryBlocksCrossHostRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("cross-host redirect should never be followed: %s", r.URL)
		w.WriteHeader(http.StatusOK)
	}))
	defer other.Close()

	srv := openLibraryStandIn(t, nil, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/isbn/9780001100015.json" {
			http.Redirect(w, r, other.URL+"/books/OL50001M.json", http.StatusFound)
			return true
		}
		return false
	})
	ol := &OpenLibrary{BaseURL: srv.URL}
	if _, err := ol.BookBy(context.Background(), "isbn", "9780001100015", "en"); err == nil {
		t.Fatal("expected error on cross-host redirect")
	}
}
