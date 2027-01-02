package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// A book read once opens from disk, also while the server is down; a refresh
// asks the server and hears what it says.
func TestBooksAreKeptOnDisk(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	var asks, status atomic.Int32
	status.Store(200)
	book := bookFixture(t, "book")
	b := Books{Store: st, Service: testService(t, func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(book))
	})}
	ctx := context.Background()
	read := func(ctx context.Context, wantAsks int32, wantErr error) {
		t.Helper()
		got, err := b.Book(ctx, "bk-salt-lantern", "en")
		if !errors.Is(err, wantErr) || err == nil && len(got.Editions) != 5 || asks.Load() != wantAsks {
			t.Fatalf("%q with %d editions, %v, after %d asks (want %d)", got.ID, len(got.Editions), err, asks.Load(), wantAsks)
		}
	}
	status.Store(503)
	read(ctx, 1, ErrServiceUnavailable) // a failure is not kept
	status.Store(200)
	read(ctx, 2, nil)
	status.Store(404)
	read(ctx, 2, nil)
	read(NoCache(ctx), 3, ErrNotFound)

	// An old answer still opens at once and is asked again behind it.
	status.Store(200)
	k, _ := LoadKept[Book](ctx, st, bookKey("bk-salt-lantern", "en"))
	k.At = k.At.Add(-booksFresh)
	putKept(t, st, bookKey("bk-salt-lantern", "en"), k)
	got, err := b.Book(ctx, "bk-salt-lantern", "en")
	if err != nil || got.ID == "" {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if k, ok := LoadKept[Book](ctx, st, bookKey("bk-salt-lantern", "en")); ok && time.Since(k.At) < booksFresh/2 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the old answer was not asked again")
		}
	}
	read(ctx, 4, nil)

	// Found by its ISBN, the book is kept as itself.
	if _, err := b.BookBy(ctx, "isbn", "9780001100015", "de"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Book(ctx, "bk-salt-lantern", "de"); err != nil || asks.Load() != 5 {
		t.Fatalf("%v after %d asks", err, asks.Load())
	}
	// Each language is kept by itself.
	if _, err := b.Book(ctx, "bk-salt-lantern", "fr"); err != nil || asks.Load() != 6 {
		t.Fatalf("another language: %v after %d asks", err, asks.Load())
	}
}

func putKept(t *testing.T, st *database.Store, key string, k Kept[Book]) {
	t.Helper()
	b, err := json.Marshal(k)
	if err == nil {
		err = LookupCache{Store: st}.Put(context.Background(), key, b, k.At, time.Now().Add(time.Hour))
	}
	if err != nil {
		t.Fatal(err)
	}
}

var bookPaths = []string{"/metadata/v1/books/search", "/metadata/v1/books/b1", "/metadata/v1/books/authors/a1", "/metadata/v1/img/book/b1/500.webp",
	"/metadata/v1/img/book-edition/e1/500.webp", "/metadata/v1/img/author/a1/500.webp"}

func booksGate(t *testing.T, mode Mode, extras ...string) func(path string) bool {
	t.Helper()
	m := NewModes(func(string) string { return "" })
	if err := errors.Join(m.Set(mode), m.SetExtras(extras)); err != nil {
		t.Fatal(err)
	}
	g := &Gate{Next: &extrasSink{}, Modes: m}
	return func(path string) bool {
		req, _ := http.NewRequest(http.MethodGet, "https://api.holyarrs.com"+path, nil)
		resp, err := g.RoundTrip(req)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return true
	}
}

// With the books switch off no mode sends anything about books, and Settings
// and its API do not know them.
func TestBooksOffAsksAndShowsNothing(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "")
	for _, mode := range []Mode{ModeServer, ModeOwn, ModeOff} {
		ask := booksGate(t, mode, "books", "wiki")
		for _, p := range bookPaths {
			if ask(p) {
				t.Errorf("%s: %s was sent", mode, p)
			}
		}
	}
	_, srv := modeRig(t, nil)
	for _, body := range []string{`{"extras":["books"]}`, `{"mode":"own+books"}`} {
		if st, _ := modeCall(t, srv, "PUT", "/api/v1/settings/metadata", body); body[2] == 'e' && st != 400 {
			t.Errorf("%s: %d", body, st)
		}
		if _, a := modeCall(t, srv, "GET", "/api/v1/settings/metadata", ""); sourceState(a, "books") != "" || len(a["extras"].([]any)) != 0 || len(a["sources"].([]any)) != len(SourceTable) {
			t.Errorf("after %s: %v", body, a)
		}
	}
}

// With the switch on, Your own keys asks about books only once they are
// ticked by name: "all" from before there were books does not mean them.
func TestBooksExtraIsTickedByName(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", startup.Books)
	for _, c := range []struct {
		mode   Mode
		extras []string
		want   bool
	}{{ModeServer, nil, true}, {ModeOwn, nil, false}, {ModeOwn, []string{"on"}, false}, {ModeOwn, ExtraIDs, false}, {ModeOwn, []string{"books"}, true}, {ModeOff, []string{"books"}, false}} {
		ask := booksGate(t, c.mode, c.extras...)
		for _, p := range bookPaths {
			if ask(p) != c.want {
				t.Errorf("%s with %v: %s, want sent %v", c.mode, c.extras, p, c.want)
			}
		}
	}
	if booksGate(t, ModeOwn, "books")("/metadata/v1/img/artist/x/500.webp") {
		t.Error("books let another picture through")
	}
	for raw, want := range map[string]string{"own+extras": "streaming,charts,wiki,anime", "own+books": "books", "own+extras+books": "streaming,charts,wiki,anime,books"} {
		if m := NewModes(envOf(map[string]string{EnvMode: raw})); m.BadValue() != "" || strings.Join(m.ActiveExtras(), ",") != want {
			t.Errorf("%s: %v", raw, m.ActiveExtras())
		}
	}
	h, srv := modeRig(t, nil)
	// Under Your own keys, books work directly via Open Library (without touching api.holyarrs.com)
	// until the owner explicitly ticks the "books" extra to use the HolyArrs server instead.
	if _, a := modeCall(t, srv, "PUT", "/api/v1/settings/metadata", `{"mode":"own","extras":true}`); sourceState(a, "books") != "on" || h.Modes.ExtraOn(BooksExtra) || !slices.Contains(a["hosts"].([]any), any("openlibrary.org")) || !slices.Contains(a["hosts"].([]any), any("covers.openlibrary.org")) {
		t.Errorf("all: %v", a)
	}
	if _, a := modeCall(t, srv, "PUT", "/api/v1/settings/metadata", `{"extras":["books"]}`); sourceState(a, "books") != "on" || !slices.Contains(a["hosts"].([]any), any("api.holyarrs.com")) || slices.Contains(a["hosts"].([]any), any("openlibrary.org")) {
		t.Errorf("ticked: %v", a)
	}
	again := NewModes(func(string) string { return "" })
	again.LoadMode(context.Background(), h.Store.Read())
	if !again.ExtraOn(BooksExtra) {
		t.Error("the tick was lost at a restart")
	}
}
