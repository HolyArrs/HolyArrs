package requests

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

type fakeBookSource struct {
	books map[string]metadata.Book
}

func (f *fakeBookSource) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	if b, ok := f.books[id]; ok {
		return b, nil
	}
	return metadata.Book{}, metadata.ErrNotFound
}

func (f *fakeBookSource) BookBy(_ context.Context, site, value, _ string) (metadata.Book, error) {
	for _, b := range f.books {
		if b.IDs[site] == value {
			return b, nil
		}
	}
	return metadata.Book{}, metadata.ErrNotFound
}

func (f *fakeBookSource) Search(context.Context, metadata.BookQuery) (metadata.BookPage, error) {
	return metadata.BookPage{}, nil
}

func (f *fakeBookSource) Cover(b metadata.Book) string {
	if b.Cover == nil {
		return ""
	}
	return "/api/v1/artwork/img/book/" + b.ID + "/500.webp"
}

func (f *fakeBookSource) Photo(metadata.BookAuthor) string { return "" }

func (f *fakeBookSource) Author(context.Context, string, int) (metadata.BookAuthor, error) {
	return metadata.BookAuthor{}, metadata.ErrNotFound
}

func (f *fakeBookSource) Series(context.Context, string) (metadata.BookSeries, error) {
	return metadata.BookSeries{}, metadata.ErrNotFound
}

func bookRig(t *testing.T) *rig {
	t.Helper()
	t.Setenv("HOLYARRS_FLAGS", "books")
	r := newRig(t)
	dir := filepath.Join(t.TempDir(), "books")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.st.Write(context.Background(), func(tx *sql.Tx) error {
		lf := mediafiles.LibraryFolder{Path: dir, Kind: "book", Health: "ok"}
		_, err := database.Insert(tx, "library_folders", &lf, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r.svc.Library.Books = &fakeBookSource{books: map[string]metadata.Book{
		"bk-salt": {
			ID: "bk-salt", Title: "The Salt Lantern", FirstPublished: "2015-03-10",
			Authors: []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
			Editions: []metadata.BookEdition{
				{ID: "ed-salt-eb", Format: metadata.BookEbook, Title: "The Salt Lantern", Published: "2015-03-10"},
				{ID: "ed-salt-au", Format: metadata.BookAudiobook, Title: "The Salt Lantern", Published: "2015-09-01", Narrators: []string{"Imogen Vale"}, LengthMS: 48_000_000},
			},
			PreferredEbook: "ed-salt-eb", PreferredAudiobook: "ed-salt-au",
		},
		"bk-drowned": {
			ID: "bk-drowned", Title: "The Drowned Observatory", FirstPublished: "2018-10-02",
			Authors: []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
			Editions: []metadata.BookEdition{
				{ID: "ed-dr-eb", Format: metadata.BookEbook, Title: "The Drowned Observatory", Published: "2018-10-02"},
				{ID: "ed-dr-au", Format: metadata.BookAudiobook, Title: "The Drowned Observatory", Published: "2018-10-02"},
			},
		},
		"bk-velvet": {
			ID: "bk-velvet", Title: "The Velvet Tide", FirstPublished: "2019-02-14", Adult: true,
			Authors:  []metadata.BookAuthorName{{ID: "au-tobias", Name: "Tobias Renn"}},
			Editions: []metadata.BookEdition{{ID: "ed-vel-eb", Format: metadata.BookEbook, Title: "The Velvet Tide", Published: "2019-02-14"}},
		},
	}}
	return r
}

func TestAskBookPerFormLimitsApprovalAndReady(t *testing.T) {
	r := bookRig(t)
	ctx := context.Background()

	// Limit Ana to 2 books per week.
	two := 2
	if err := SetPersonLimit(ctx, r.st, r.ana.UserID, PersonLimit{Books: &two}); err != nil {
		t.Fatal(err)
	}

	// Ana asks for ebook, then audiobook of the same book: two separate asks.
	ebRes, err := r.svc.AskBook(ctx, r.ana, "holyarrs:bk-salt", "ebook")
	if err != nil {
		t.Fatalf("ask ebook: %v", err)
	}
	if ebRes.Ask.Kind != "book" || ebRes.Ask.BookFormat != "ebook" {
		t.Fatalf("ebook ask = %+v", ebRes.Ask)
	}
	auRes, err := r.svc.AskBook(ctx, r.ana, "holyarrs:bk-salt", "audiobook")
	if err != nil {
		t.Fatalf("ask audiobook: %v", err)
	}
	if auRes.Ask.ID == ebRes.Ask.ID || auRes.Ask.BookFormat != "audiobook" {
		t.Fatalf("audiobook ask should be separate: eb=%d au=%+v", ebRes.Ask.ID, auRes.Ask)
	}

	// Asking for the same form again joins without spending limit.
	joinRes, err := r.svc.AskBook(ctx, r.bo, "holyarrs:bk-salt", "ebook")
	if err != nil || !joinRes.Joined || joinRes.Ask.ID != ebRes.Ask.ID {
		t.Fatalf("join ebook: res=%+v err=%v", joinRes, err)
	}

	// Third book ask hits the weekly limit of 2 with retry_at.
	_, err = r.svc.AskBook(ctx, r.ana, "holyarrs:bk-drowned", "ebook")
	var le *LimitError
	if !errors.As(err, &le) || le.Kind != KindBooks || le.PerWeek != 2 {
		t.Fatalf("expected KindBooks limit error, got %v", err)
	}

	// Approving the audiobook ask creates ONLY the audiobook Copy (never the ebook Copy).
	auApproved, err := r.svc.Approve(ctx, auRes.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || auApproved.TitleID == nil {
		t.Fatalf("approve audiobook: %+v err=%v", auApproved, err)
	}
	tid := *auApproved.TitleID
	vs, err := database.Select[mediafiles.Version](ctx, r.st.Read(), "versions", "title_id = ? ORDER BY is_main DESC, id", tid)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].BookFormat != mediafiles.BookAudiobook {
		t.Fatalf("expected ONLY audiobook version after approving audiobook ask, got %+v", vs)
	}

	// Now approve the ebook ask: adds ONLY the ebook Version beside the audiobook.
	ebApproved, err := r.svc.Approve(ctx, ebRes.Ask.ID, r.luis, ApproveOptions{})
	if err != nil || ebApproved.TitleID == nil || *ebApproved.TitleID != tid {
		t.Fatalf("approve ebook: %+v err=%v", ebApproved, err)
	}
	vs, err = database.Select[mediafiles.Version](ctx, r.st.Read(), "versions", "title_id = ? ORDER BY is_main DESC, id", tid)
	if err != nil || len(vs) != 2 {
		t.Fatalf("expected 2 versions (audiobook + ebook), got %+v err=%v", vs, err)
	}

	// Asking for an owned form now returns InLibraryError.
	_, err = r.svc.AskBook(ctx, r.bo, "holyarrs:bk-salt", "audiobook")
	var inLib *InLibraryError
	if !errors.As(err, &inLib) || !inLib.Book || inLib.BookFormat != "audiobook" || inLib.TitleID != tid {
		t.Fatalf("expected InLibraryError for audiobook, got %v", err)
	}

	// Mark ONLY the ebook Copy in_library: ebook ask becomes available, audiobook stays approved!
	if err := r.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE slots SET state = 'in_library' WHERE version_id IN (SELECT id FROM versions WHERE title_id = ? AND book_format = 'ebook')`, tid)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	n, err := r.svc.CheckReady(ctx)
	if err != nil || n != 1 {
		t.Fatalf("CheckReady after ebook only: n=%d err=%v", n, err)
	}
	var ebState, auState string
	_ = r.st.Read().QueryRow("SELECT state FROM asks WHERE id = ?", ebRes.Ask.ID).Scan(&ebState)
	_ = r.st.Read().QueryRow("SELECT state FROM asks WHERE id = ?", auRes.Ask.ID).Scan(&auState)
	if ebState != domain.AskAvailable || auState != domain.AskApproved {
		t.Fatalf("ebook=%s (want available), audiobook=%s (want approved)", ebState, auState)
	}
}

func TestAskBookPermissionsKidsNeverAddAndSwitchOff(t *testing.T) {
	r := bookRig(t)
	ctx := context.Background()

	// Hidden Books part refuses book requests.
	noBooks := r.ana
	noBooks.Hidden = []string{"books"}
	if _, err := r.svc.AskBook(ctx, noBooks, "holyarrs:bk-salt", "ebook"); !errors.Is(err, ErrAboveLimit) {
		t.Fatalf("expected ErrAboveLimit when books hidden, got %v", err)
	}

	// Kid can ask for non-adult book, refused adult book.
	kid := r.ana
	kid.MaxRating = "PG"
	if _, err := r.svc.AskBook(ctx, kid, "holyarrs:bk-velvet", "ebook"); !errors.Is(err, ErrAboveLimit) {
		t.Fatalf("expected Kid refused adult book, got %v", err)
	}
	res, err := r.svc.AskBook(ctx, kid, "holyarrs:bk-salt", "ebook")
	if err != nil {
		t.Fatalf("expected Kid allowed non-adult book, got %v", err)
	}

	// Never-add refuses asking for that book.
	if err := r.st.Write(ctx, func(tx *sql.Tx) error {
		n := mediafiles.NeverAdd{Kind: "book", SourceIDs: map[string]string{"holyarrs": "bk-drowned"}, Name: "The Drowned Observatory"}
		_, err := database.Insert(tx, "never_add", &n, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.AskBook(ctx, r.ana, "holyarrs:bk-drowned", "ebook"); !errors.Is(err, library.ErrBookNeverAdd) {
		t.Fatalf("expected ErrBookNeverAdd, got %v", err)
	}

	// Save custom books_per_week while books is ON, then turn switch OFF and
	// verify hidden book asks, waiting count, and preserved book settings/limits.
	three := 3
	if err := SetPersonLimit(ctx, r.st, r.ana.UserID, PersonLimit{Books: &three}); err != nil {
		t.Fatal(err)
	}
	set, _ := ReadSettings(ctx, r.st.Read())
	set.BooksPerWeek = 4
	if err := SaveSettings(ctx, r.st, set, domain.System); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOLYARRS_FLAGS", "")

	m := http.NewServeMux()
	(&AskHandlers{Svc: r.svc, Store: r.st, Person: func(*http.Request) Person { return r.luis }, Actor: func(*http.Request) domain.Actor { return domain.System }}).Routes(m)

	// GET /api/v1/asks hides the book ask while books is off.
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/asks", nil))
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "The Salt Lantern") {
		t.Fatalf("expected book ask hidden when off: code=%d body=%s", rec.Code, rec.Body.String())
	}
	// GET /api/v1/messages waiting count excludes hidden book asks.
	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/messages", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"waiting":0`) {
		t.Fatalf("expected waiting:0 when books off: code=%d body=%s", rec.Code, rec.Body.String())
	}
	// GET /api/v1/settings/asks while off omits all book fields.
	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/settings/asks", nil))
	if rec.Code != 200 {
		t.Fatalf("get settings off: %d %s", rec.Code, rec.Body.String())
	}
	for _, k := range []string{"books_per_week", "book_library_folder_id", "ebook_pick_rules_id", "audiobook_pick_rules_id"} {
		if strings.Contains(rec.Body.String(), k) {
			t.Fatalf("GET /settings/asks leaked %q while books switch is off: %s", k, rec.Body.String())
		}
	}
	// PUT /api/v1/settings/asks while off preserves BooksPerWeek = 4.
	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/settings/asks", strings.NewReader(`{"movies_per_week":9}`)))
	if rec.Code != 200 {
		t.Fatalf("put settings off: %d %s", rec.Code, rec.Body.String())
	}
	gotSet, _ := ReadSettings(ctx, r.st.Read())
	if gotSet.BooksPerWeek != 4 {
		t.Fatalf("BooksPerWeek lost while switch off: got %d, want 4", gotSet.BooksPerWeek)
	}
	// PUT /api/v1/ask-limits/{id} while off preserves books_per_week = 3.
	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/ask-limits/2", strings.NewReader(`{"movies_per_week":5}`)))
	if rec.Code != 200 {
		t.Fatalf("put limit off: %d %s", rec.Code, rec.Body.String())
	}
	gotBk, _ := PersonBookLimit(ctx, r.st.Read(), r.ana.UserID)
	if gotBk == nil || *gotBk != 3 {
		t.Fatalf("person books_per_week lost while switch off: got %v, want 3", gotBk)
	}
	_ = res
}
