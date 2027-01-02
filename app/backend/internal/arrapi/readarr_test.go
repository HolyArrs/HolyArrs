package arrapi

import (
	"bytes"
	"context"
	"database/sql"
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
	lf, err := library.AddFolder(ctx, st, library.FolderInput{Path: booksDir, Kind: "book", Label: "Books"}, nil, domain.System)
	if err != nil {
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

	// 6. Search & RefreshAuthor commands + polling GET /command/{id} and GET /command.
	rec = send("POST", "/readarr/api/v1/command", map[string]any{"name": "BookSearch", "bookIds": []int64{added.ID}})
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusCreated || !strings.Contains(loc, "/readarr/api/v1/command/") {
		t.Fatalf("command BookSearch: %d %s loc=%q", rec.Code, rec.Body, loc)
	}
	if rec = send("GET", loc, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"BookSearch"`) {
		t.Fatalf("poll BookSearch: %d %s", rec.Code, rec.Body)
	}
	if rec = send("GET", "/readarr/api/v1/command", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"BookSearch"`) {
		t.Fatalf("list commands: %d %s", rec.Code, rec.Body)
	}
	rec = send("POST", "/readarr/api/v1/command", map[string]any{"name": "RefreshAuthor"})
	loc = rec.Header().Get("Location")
	if rec.Code != http.StatusCreated || !strings.Contains(loc, "/readarr/api/v1/command/") {
		t.Fatalf("command RefreshAuthor: %d %s loc=%q", rec.Code, rec.Body, loc)
	}
	if rec = send("GET", loc, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"RefreshAuthor"`) {
		t.Fatalf("poll RefreshAuthor: %d %s", rec.Code, rec.Body)
	}

	// 6b. Multi-part audiobook must count as 1 book file (not 80) in author stats.
	var secondBookID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		t2 := &mediafiles.Title{Kind: "book", Name: "The Drowned Observatory", SortName: "Drowned Observatory", Status: "released",
			SourceIDs: map[string]string{"holyarrs": "bk-obs"}, MetadataSource: "holyarrs", KeepUpToDate: true,
			NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, State: "active", Tags: []string{}}
		if _, err := database.Insert(tx, "titles", t2, domain.System); err != nil {
			return err
		}
		secondBookID = t2.ID
		var auID int64
		if err := tx.QueryRow(`SELECT id FROM book_authors LIMIT 1`).Scan(&auID); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO book_author_titles (author_id, title_id, position) VALUES (?, ?, 0)`, auID, t2.ID); err != nil {
			return err
		}
		it := &mediafiles.Item{TitleID: t2.ID, Kind: "book", KeepUpToDate: true}
		if _, err := database.Insert(tx, "items", it, domain.System); err != nil {
			return err
		}
		v := &mediafiles.Version{TitleID: t2.ID, Label: "Audiobook", PickRulesID: profs[0].ID, LibraryFolderID: lf.ID, FolderName: "Observatory", KeepUpToDate: true, IsMain: true, AudioLanguages: []string{}, BookFormat: mediafiles.BookAudiobook}
		if _, err := database.Insert(tx, "versions", v, domain.System); err != nil {
			return err
		}
		var parentID int64
		for i := 0; i < 8; i++ {
			f := &mediafiles.File{VersionID: v.ID, RelativePath: "Observatory/Part" + itoa(int64(i+1)) + ".mp3", Role: "main", Size: 1024, State: "present", Origin: "imported", PlacedBy: "copy"}
			if i > 0 {
				p := parentID
				f.ParentFileID = &p
			}
			if _, err := database.Insert(tx, "files", f, domain.System); err != nil {
				return err
			}
			if i == 0 {
				parentID = f.ID
			}
		}
		_, err := database.Insert(tx, "slots", &mediafiles.Slot{ItemID: it.ID, VersionID: v.ID, State: mediafiles.SlotInLibrary, FileID: &parentID}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rec = send("GET", "/readarr/api/v1/author", nil)
	var authors []struct {
		Statistics struct {
			BookCount      int     `json:"bookCount"`
			BookFileCount  int     `json:"bookFileCount"`
			PercentOfBooks float64 `json:"percentOfBooks"`
		} `json:"statistics"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &authors); err != nil || len(authors) != 1 {
		t.Fatalf("author stats parse: %d %s", rec.Code, rec.Body)
	}
	if authors[0].Statistics.BookCount != 2 || authors[0].Statistics.BookFileCount != 1 || authors[0].Statistics.PercentOfBooks != 50 {
		t.Fatalf("multi-part audiobook inflated author stats: %+v", authors[0].Statistics)
	}
	if rec = send("DELETE", "/readarr/api/v1/book/"+itoa(secondBookID), nil); rec.Code != http.StatusOK {
		t.Fatalf("delete second book: %d %s", rec.Code, rec.Body)
	}

	// 6c. DELETE /queue/{id} recognizes book downloads on the readarr side (reaches Downloads instead of 404).
	var slotID int64
	_ = st.Read().QueryRow(`SELECT s.id FROM slots s JOIN items i ON i.id = s.item_id WHERE i.title_id = ? LIMIT 1`, added.ID).Scan(&slotID)
	var dlID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		dlr := &domain.Downloader{Name: "qBit", Adapter: "qbittorrent", Protocol: "torrent", URL: "http://127.0.0.1:8080", CategoryBooks: "books", AfterImport: "leave", State: "ok", PathMap: []domain.PathMap{}}
		dlrID, err := database.Insert(tx, "downloaders", dlr, domain.System)
		if err != nil {
			return err
		}
		d := &domain.Download{DownloaderID: dlrID, SlotIDs: []int64{slotID}, ExternalID: "book-hash-1", State: "downloading", FilesSeen: []domain.SeenFile{}}
		id, err := database.Insert(tx, "downloads", d, domain.System)
		dlID = id
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if on, err := (&handler{Deps: Deps{Store: st}, side: "readarr"}).downloadOnSide(ctx, dlID); err != nil || !on {
		t.Fatalf("downloadOnSide(readarr) for book download = %v, %v; want true", on, err)
	}
	if rec = send("DELETE", "/readarr/api/v1/queue/"+itoa(dlID*1000)+"?removeFromClient=false", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("DELETE /readarr/api/v1/queue/{id}: got %d %s, want 503 (past downloadOnSide)", rec.Code, rec.Body)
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
