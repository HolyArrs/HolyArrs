package arrapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/secrets"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

type fakeBookSource struct {
	books map[string]metadata.Book
}

func (f fakeBookSource) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	id = strings.TrimPrefix(id, mediafiles.BookIDKey+":")
	b, ok := f.books[id]
	if !ok {
		return metadata.Book{}, database.ErrNotFound
	}
	return b, nil
}
func (f fakeBookSource) BookBy(_ context.Context, _, _, _ string) (metadata.Book, error) {
	return metadata.Book{}, database.ErrNotFound
}
func (f fakeBookSource) Search(_ context.Context, q metadata.BookQuery) (metadata.BookPage, error) {
	var out []metadata.BookRow
	needle := strings.ToLower(q.Text)
	for _, b := range f.books {
		if needle == "" || strings.Contains(strings.ToLower(b.Title), needle) {
			out = append(out, metadata.BookRow{
				ID:             b.ID,
				Title:          b.Title,
				Subtitle:       b.Subtitle,
				Authors:        b.Authors,
				FirstPublished: b.FirstPublished,
				Language:       b.Language,
			})
		}
	}
	return metadata.BookPage{Books: out, TotalResults: len(out), TotalPages: 1}, nil
}
func (f fakeBookSource) Cover(metadata.Book) string        { return "" }
func (f fakeBookSource) Photo(metadata.BookAuthor) string  { return "" }
func (f fakeBookSource) Author(_ context.Context, _ string, _ int) (metadata.BookAuthor, error) {
	return metadata.BookAuthor{}, database.ErrNotFound
}
func (f fakeBookSource) Series(_ context.Context, _ string) (metadata.BookSeries, error) {
	return metadata.BookSeries{}, database.ErrNotFound
}

func TestReadarrSide_EndToEndAndSwitchOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	st := settingsStore(t)
	ctx := context.Background()
	v, err := secrets.Open(ctx, st, make([]byte, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	booksDir := t.TempDir()
	if _, err := library.AddFolder(ctx, st, library.FolderInput{Path: booksDir, Kind: "book", Label: "Books"}, nil, domain.System); err != nil {
		t.Fatal(err)
	}
	q := jobs.New(st, jobs.Options{})
	bs := fakeBookSource{books: map[string]metadata.Book{
		"bk-lantern": {
			ID:             "bk-lantern",
			Title:          "The Salt Lantern",
			FirstPublished: "2015-03-10",
			Language:       "en",
			Overview:       "A lantern on Harrow Point.",
			Genres:         []string{"Fantasy"},
			Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
			Editions: []metadata.BookEdition{
				{ID: "ed-lantern-eb", Format: "ebook", Published: "2015-03-10", Pages: 412},
				{ID: "ed-lantern-au", Format: "audiobook", Published: "2015-09-01", Narrators: []string{"Imogen Vale"}, LengthMS: 48_000_000},
			},
		},
	}}
	lib := &library.Service{Store: st, Queue: q, Books: bs}
	var savedSrc []domain.Source
	srv := Readarr(Deps{Store: st, Library: lib, Queue: q, Secrets: v, SourceSaved: func(s domain.Source) { savedSrc = append(savedSrc, s) }})
	callerCtx := webserver.ContextWith(ctx, webserver.Caller{
		UserID: 1, Via: "api_key", Role: webserver.RoleOwner,
		Perms:  webserver.DefaultPerms(webserver.RoleOwner),
		Scopes: []string{webserver.ScopeCompat},
	})
	send := func(method, path string, body any) *httptest.ResponseRecorder {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewReader(b)).WithContext(callerCtx))
		return rec
	}

	// 1. System status.
	rec := send("GET", "/readarr/api/v1/system/status", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"appName":"Readarr"`) || rec.Header().Get("X-Application-Version") != ReadarrVersion {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}

	// 2. Root folders, quality profiles, metadata profiles.
	rec = send("GET", "/readarr/api/v1/rootfolder", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), booksDir) {
		t.Fatalf("rootfolder: %d %s", rec.Code, rec.Body)
	}
	rec = send("GET", "/readarr/api/v1/qualityprofile", nil)
	var profs []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &profs); err != nil || rec.Code != http.StatusOK || len(profs) < 2 {
		t.Fatalf("qualityprofile: %d %s", rec.Code, rec.Body)
	}
	rec = send("GET", "/readarr/api/v1/metadataprofile", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Standard"`) {
		t.Fatalf("metadataprofile: %d %s", rec.Code, rec.Body)
	}

	// 3. Lookup book.
	rec = send("GET", "/readarr/api/v1/book/lookup?term=Lantern", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"foreignBookId":"bk-lantern"`) {
		t.Fatalf("book/lookup: %d %s", rec.Code, rec.Body)
	}

	// 4. Add book via POST /book.
	rec = send("POST", "/readarr/api/v1/book", map[string]any{
		"foreignBookId":    "bk-lantern",
		"qualityProfileId": profs[0].ID,
		"rootFolderPath":   booksDir,
		"monitored":        true,
		"addOptions":       map[string]any{"searchForNewBook": true},
	})
	var added struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &added); err != nil || rec.Code != http.StatusCreated || added.ID <= 0 || added.Title != "The Salt Lantern" {
		t.Fatalf("add book: %d %s", rec.Code, rec.Body)
	}

	// 5. Author list, book list, get book, wanted/missing, queue, history.
	if rec = send("GET", "/readarr/api/v1/author", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Mara Ellwood"`) {
		t.Fatalf("author list: %d %s", rec.Code, rec.Body)
	}
	if rec = send("GET", "/readarr/api/v1/book", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"The Salt Lantern"`) {
		t.Fatalf("book list: %d %s", rec.Code, rec.Body)
	}
	if rec = send("GET", "/readarr/api/v1/wanted/missing", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"totalRecords":1`) {
		t.Fatalf("wanted/missing: %d %s", rec.Code, rec.Body)
	}
	if rec = send("GET", "/readarr/api/v1/queue", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"records":[]`) {
		t.Fatalf("queue: %d %s", rec.Code, rec.Body)
	}
	if rec = send("GET", "/readarr/api/v1/history", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"records":[]`) {
		t.Fatalf("history: %d %s", rec.Code, rec.Body)
	}

	// 6. Search command.
	rec = send("POST", "/readarr/api/v1/command", map[string]any{"name": "BookSearch", "bookIds": []int64{added.ID}})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Header().Get("Location"), "/readarr/api/v1/command/") {
		t.Fatalf("command BookSearch: %d %s loc=%q", rec.Code, rec.Body, rec.Header().Get("Location"))
	}

	// 7. Prowlarr book indexer sync.
	h := &handler{side: "readarr"}
	rec = send("POST", "/readarr/api/v1/indexer?forceSave=true", prowlarrBody(h, "torznab", map[string]any{"categories": []any{7020.0, 3030.0}}))
	if rec.Code != http.StatusCreated || len(savedSrc) != 1 || !slices.Contains(savedSrc[0].Kinds, "book") {
		t.Fatalf("indexer sync: %d %s saved=%+v", rec.Code, rec.Body, savedSrc)
	}

	// 8. Delete book.
	if rec = send("DELETE", "/readarr/api/v1/book/"+itoa(added.ID), nil); rec.Code != http.StatusOK {
		t.Fatalf("delete book: %d %s", rec.Code, rec.Body)
	}
	if rec = send("GET", "/readarr/api/v1/book/"+itoa(added.ID), nil); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted book still found: %d %s", rec.Code, rec.Body)
	}

	// 9. Switch off -> /readarr answers 404.
	t.Setenv("HOLYARRS_FLAGS", "")
	if rec = send("GET", "/readarr/api/v1/system/status", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("with books switch off, expected 404, got %d %s", rec.Code, rec.Body)
	}
}
