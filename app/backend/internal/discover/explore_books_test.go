package discover

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/music"
)

type stubBookSrc struct {
	rows  []metadata.BookRow
	books map[string]metadata.Book
}

func (s *stubBookSrc) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	if b, ok := s.books[id]; ok {
		return b, nil
	}
	return metadata.Book{}, metadata.ErrNotFound
}

func (s *stubBookSrc) BookBy(context.Context, string, string, string) (metadata.Book, error) {
	return metadata.Book{}, metadata.ErrNotFound
}

func (s *stubBookSrc) Search(_ context.Context, q metadata.BookQuery) (metadata.BookPage, error) {
	var out []metadata.BookRow
	want := strings.ToLower(q.Text)
	for _, r := range s.rows {
		if want == "" || strings.Contains(strings.ToLower(r.Title), want) {
			out = append(out, r)
		}
	}
	return metadata.BookPage{Page: 1, TotalPages: 1, TotalResults: len(out), Books: out}, nil
}

func (s *stubBookSrc) Cover(b metadata.Book) string { return "/api/v1/artwork/img/book/" + b.ID + "/500.webp" }
func (s *stubBookSrc) Photo(metadata.BookAuthor) string { return "" }
func (s *stubBookSrc) Author(context.Context, string, int) (metadata.BookAuthor, error) {
	return metadata.BookAuthor{}, metadata.ErrNotFound
}
func (s *stubBookSrc) Series(context.Context, string) (metadata.BookSeries, error) {
	return metadata.BookSeries{}, metadata.ErrNotFound
}

func TestSearchAndExploreBooksKidHiddenAndSwitchOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	st, err := database.Open(filepath.Join(t.TempDir(), "db.sqlite"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	src := &stubBookSrc{
		rows: []metadata.BookRow{
			{ID: "bk-salt", Title: "The Salt Lantern", Authors: []metadata.BookAuthorName{{ID: "au-1", Name: "Mara Ellwood"}}, FirstPublished: "2015", HasEbook: true, HasAudiobook: true},
			{ID: "bk-adult", Title: "The Velvet Tide", Authors: []metadata.BookAuthorName{{ID: "au-2", Name: "Tobias Renn"}}, FirstPublished: "2019", Adult: true, HasEbook: true},
		},
		books: map[string]metadata.Book{
			"bk-salt":  {ID: "bk-salt", Title: "The Salt Lantern", Authors: []metadata.BookAuthorName{{ID: "au-1", Name: "Mara Ellwood"}}, FirstPublished: "2015"},
			"bk-adult": {ID: "bk-adult", Title: "The Velvet Tide", Authors: []metadata.BookAuthorName{{ID: "au-2", Name: "Tobias Renn"}}, FirstPublished: "2019", Adult: true},
		},
	}
	lib := &library.Service{Store: st, Books: src}

	view := metadata.View{}
	th := &TitleHandlers{
		Store:   st,
		Library: lib,
		KidMax:  func(*http.Request) metadata.View { return view },
		TitleView: func(context.Context, mediafiles.Title) (TitleView, error) {
			return TitleView{}, nil
		},
	}

	// Regular member sees both books in /api/v1/books/search and /api/v1/explore/books.
	rec := httptest.NewRecorder()
	th.searchBooks(rec, httptest.NewRequest("GET", "/api/v1/books/search?q=the", nil))
	if rec.Code != 200 {
		t.Fatalf("searchBooks: %d %s", rec.Code, rec.Body.String())
	}
	var sr struct{ Books []BookSearchItem `json:"books"` }
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil || len(sr.Books) != 2 {
		t.Fatalf("expected 2 books for regular user, got %+v err=%v", sr.Books, err)
	}

	rec = httptest.NewRecorder()
	th.exploreBooks(rec, httptest.NewRequest("GET", "/api/v1/explore/books", nil))
	if rec.Code != 200 {
		t.Fatalf("exploreBooks: %d %s", rec.Code, rec.Body.String())
	}
	var er struct{ Rows []BookExploreRow `json:"rows"` }
	if err := json.Unmarshal(rec.Body.Bytes(), &er); err != nil || len(er.Rows) == 0 || len(er.Rows[0].Items) != 2 {
		t.Fatalf("expected explore books row with 2 items, got %+v err=%v", er.Rows, err)
	}

	// Kid account filters out adult books in both search and explore.
	view = metadata.View{Max: "PG"}
	rec = httptest.NewRecorder()
	th.searchBooks(rec, httptest.NewRequest("GET", "/api/v1/books/search?q=the", nil))
	sr.Books = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &sr)
	if len(sr.Books) != 1 || sr.Books[0].BookID != "bk-salt" {
		t.Fatalf("Kid search should hide adult book: got %+v", sr.Books)
	}
	rec = httptest.NewRecorder()
	th.exploreBooks(rec, httptest.NewRequest("GET", "/api/v1/explore/books", nil))
	er.Rows = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &er)
	if len(er.Rows) != 1 || len(er.Rows[0].Items) != 1 || er.Rows[0].Items[0].BookID != "bk-salt" {
		t.Fatalf("Kid explore should hide adult book: got %+v", er.Rows)
	}

	// User with Books hidden gets 404 on both.
	view = metadata.View{Hidden: []string{"books"}}
	for name, fn := range map[string]http.HandlerFunc{"search": th.searchBooks, "explore": th.exploreBooks} {
		rec = httptest.NewRecorder()
		fn(rec, httptest.NewRequest("GET", "/api/v1/books/search?q=the", nil))
		if rec.Code != 404 {
			t.Fatalf("hidden books %s: got %d, want 404", name, rec.Code)
		}
	}

	// Suggest returns books when books switch is on, and hides them when off.
	view = metadata.View{}
	sg := &Suggest{
		Store:        func() *database.Store { return st },
		SafeMode:     func() bool { return false },
		PartOn:       func(parts.Part) bool { return true },
		KidMax:       func(*http.Request) metadata.View { return view },
		UserID:       func(*http.Request) int64 { return 1 },
		TitleAllowed: func(*http.Request, mediafiles.Title) bool { return true },
		TitleView:    func(context.Context, mediafiles.Title) (TitleView, error) { return TitleView{}, nil },
		Library:      func() *library.Service { return lib },
		Metadata:     func() metadata.Provider { return nil },
		Music:        func() SuggestMusic { return stubSuggestMusic{} },
	}
	rec = httptest.NewRecorder()
	sg.searchSuggest(rec, httptest.NewRequest("GET", "/api/v1/search/suggest?q=salt&kind=book", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"book_id":"bk-salt"`) {
		t.Fatalf("suggest with books on: %d %s", rec.Code, rec.Body.String())
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	rec = httptest.NewRecorder()
	sg.searchSuggest(rec, httptest.NewRequest("GET", "/api/v1/search/suggest?q=salt&kind=book", nil))
	if rec.Code != 400 {
		t.Fatalf("suggest kind=book with switch off: got %d, want 400", rec.Code)
	}
}

type stubSuggestMusic struct{}

func (stubSuggestMusic) MusicOn() bool                                           { return false }
func (stubSuggestMusic) RememberNames([]music.NameKey)                           {}
func (stubSuggestMusic) WarmNames([]music.NameKey)                               {}
func (stubSuggestMusic) LibrarySnapshot(context.Context, time.Time) (*music.LibrarySnapshot, error) {
	return nil, nil
}
func (stubSuggestMusic) AskStatesOf(context.Context, int64) (*music.AskStates, error) {
	return nil, nil
}
