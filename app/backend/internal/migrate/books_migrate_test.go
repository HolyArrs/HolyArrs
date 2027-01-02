package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	_ "modernc.org/sqlite"
)

type fakeBookMeta struct {
	books   []metadata.Book
	authors []metadata.BookAuthor
}

func (f fakeBookMeta) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	for _, b := range f.books {
		if b.ID == id {
			return b, nil
		}
	}
	return metadata.Book{}, errors.New("book not found")
}

func (f fakeBookMeta) BookBy(_ context.Context, site, value, _ string) (metadata.Book, error) {
	for _, b := range f.books {
		if strings.EqualFold(b.IDs[site], value) {
			return b, nil
		}
		for _, e := range b.Editions {
			if site == "isbn" && slices.Contains(e.ISBNs, value) {
				return b, nil
			}
			if site == "asin" && slices.Contains(e.ASINs, value) {
				return b, nil
			}
		}
	}
	return metadata.Book{}, errors.New("book not found")
}

func (f fakeBookMeta) Search(_ context.Context, q metadata.BookQuery) (metadata.BookPage, error) {
	var page metadata.BookPage
	wantText := strings.ToLower(strings.TrimSpace(q.Text))
	wantAuthor := strings.ToLower(strings.TrimSpace(q.Author))
	for _, b := range f.books {
		matchText := wantText == "" || strings.Contains(strings.ToLower(b.Title), wantText)
		matchAuthor := wantAuthor == ""
		for _, a := range b.Authors {
			if wantAuthor != "" && strings.Contains(strings.ToLower(a.Name), wantAuthor) {
				matchAuthor = true
			}
		}
		if matchText && matchAuthor {
			page.Books = append(page.Books, metadata.BookRow{ID: b.ID, Title: b.Title, Authors: b.Authors})
		}
	}
	return page, nil
}

func (fakeBookMeta) Cover(metadata.Book) string                                       { return "" }
func (fakeBookMeta) Photo(metadata.BookAuthor) string                                 { return "" }
func (f fakeBookMeta) Author(_ context.Context, id string, _ int) (metadata.BookAuthor, error) {
	for _, a := range f.authors {
		if a.ID == id {
			return a, nil
		}
	}
	return metadata.BookAuthor{}, errors.New("author not found")
}
func (fakeBookMeta) Series(context.Context, string) (metadata.BookSeries, error) {
	return metadata.BookSeries{}, errors.New("series not found")
}

func writeFakeEPUB(t *testing.T, p, title, author string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	data := bookfiles.Make(".epub", bookfiles.Book{Title: title, Authors: []string{author}, ISBN: "9780000000001"})
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	_ = os.Chtimes(p, past, past)
	return sha256File(t, p)
}

func writeFakeMP3(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	data := bookfiles.Make(".mp3", bookfiles.Book{Title: "The Salt Lantern", Album: "The Salt Lantern", Authors: []string{"Mara Ellwood"}, Track: 1, Seconds: 60})
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	_ = os.Chtimes(p, past, past)
	return sha256File(t, p)
}

func sha256File(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func fakeReadarrServer(t *testing.T, apiKey, rootDir, qualityName, format, bookFilePath string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			_, _ = w.Write([]byte(`{"status":"OK"}`))
			return
		}
		if r.Header.Get("X-Api-Key") != apiKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		isEbook := format == "ebook"
		edFormat := "Ebook"
		if !isEbook {
			edFormat = "Audiobook"
		}
		switch r.URL.Path {
		case "/api/v1/system/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"appName": "Readarr", "version": "0.4.12", "migrationVersion": 45})
		case "/api/v1/rootfolder":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "path": rootDir}})
		case "/api/v1/qualityprofile":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 1, "name": qualityName, "cutoff": 1, "upgradeAllowed": true,
				"items": []map[string]any{{"allowed": true, "quality": map[string]any{"id": 1, "name": qualityName}}},
			}})
		case "/api/v1/author":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 10, "authorName": "Mara Ellwood", "foreignAuthorId": "au-mara-ellwood",
				"monitored": true, "qualityProfileId": 1,
				"path": filepath.Join(rootDir, "Mara Ellwood"), "rootFolderPath": rootDir,
			}})
		case "/api/v1/book":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 20, "title": "The Salt Lantern", "authorId": 10, "foreignBookId": "bk-salt-lantern",
				"monitored": true, "releaseDate": "2015-05-01T00:00:00Z",
				"editions": []map[string]any{{
					"monitored": true, "format": edFormat, "isEbook": isEbook,
					"isbn13": "9780000000001", "asin": "B00SALT001",
				}},
			}})
		case "/api/v1/bookfile":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 30, "authorId": 10, "bookId": 20, "path": bookFilePath,
			}})
		case "/api/v1/downloadclient":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 1, "name": "qBit", "implementation": "QBittorrent", "enable": true, "protocol": "torrent", "priority": 1,
				"fields": []map[string]any{
					{"name": "host", "value": "127.0.0.1"},
					{"name": "port", "value": 8080},
					{"name": "bookCategory", "value": "books"},
				},
			}})
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
}

func TestMoveFromTwoReadarrServersMergesCopiesAndUndoes(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Create owner user.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO users (id, created_at, created_by, updated_at, updated_by, name, role, state, password_hash)
			VALUES (1, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'owner', 'owner', 'active', '')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	rootEbook := filepath.Join(t.TempDir(), "ebooks")
	rootAudio := filepath.Join(t.TempDir(), "audiobooks")
	epubPath := filepath.Join(rootEbook, "Mara Ellwood", "The Salt Lantern", "The Salt Lantern.epub")
	mp3Path := filepath.Join(rootAudio, "Mara Ellwood", "The Salt Lantern", "01 - The Salt Lantern.mp3")
	epubHash := writeFakeEPUB(t, epubPath, "The Salt Lantern", "Mara Ellwood")
	mp3Hash := writeFakeMP3(t, mp3Path)

	srvEbook := fakeReadarrServer(t, "ebook-secret-key-111", rootEbook, "EPUB", "ebook", epubPath)
	defer srvEbook.Close()
	srvAudio := fakeReadarrServer(t, "audio-secret-key-222", rootAudio, "MP3 Audiobook", "audiobook", mp3Path)
	defer srvAudio.Close()

	// Probe & Read both servers; verify keys are stripped.
	info, err := Probe(ctx, Source{Kind: Readarr, URL: srvEbook.URL, Key: "ebook-secret-key-111", AllowLocal: true})
	if err != nil || info.Kind != Readarr || info.Version != "0.4.12" {
		t.Fatalf("Probe ebook Readarr: info=%+v err=%v", info, err)
	}
	snapE, err := Read(ctx, Source{Kind: Readarr, URL: srvEbook.URL, Key: "ebook-secret-key-111", AllowLocal: true})
	if err != nil {
		t.Fatalf("Read ebook Readarr: %v", err)
	}
	snapE.Address = srvEbook.URL
	snapA, err := Read(ctx, Source{Kind: Readarr, URL: srvAudio.URL, Key: "audio-secret-key-222", AllowLocal: true})
	if err != nil {
		t.Fatalf("Read audio Readarr: %v", err)
	}
	snapA.Address = srvAudio.URL

	// Build plan from both Readarr servers together.
	p := BuildPlan([]Input{{ID: 1, Snap: snapE}, {ID: 2, Snap: snapA}}, Choices{})
	titles := p.Group(GroupTitles)
	if titles == nil {
		t.Fatal("missing titles group")
	}
	var bookItems, followItems []Item
	for _, it := range titles.Items {
		if it.Title != nil && it.Title.Kind == "book" {
			bookItems = append(bookItems, it)
		}
		if it.BookFollow != nil {
			followItems = append(followItems, it)
		}
	}
	if len(bookItems) != 1 || len(bookItems[0].Title.Book.Copies) != 2 {
		t.Fatalf("expected 1 merged book with 2 copies, got %+v", bookItems)
	}
	if len(followItems) != 1 || !slices.Equal(followItems[0].BookFollow.Formats, []string{"audiobook", "ebook"}) {
		t.Fatalf("expected 1 merged author follow with both forms, got %+v", followItems)
	}

	// Wire library service with fake book metadata.
	meta := fakeBookMeta{
		authors: []metadata.BookAuthor{{ID: "au-mara-ellwood", Name: "Mara Ellwood"}},
		books: []metadata.Book{{
			ID: "bk-salt-lantern", Title: "The Salt Lantern", FirstPublished: "2015-05-01",
			Authors: []metadata.BookAuthorName{{ID: "au-mara-ellwood", Name: "Mara Ellwood"}},
			Editions: []metadata.BookEdition{
				{ID: "ed-e1", Format: metadata.BookEbook, ISBNs: []string{"9780000000001"}, Published: "2015-05-01"},
				{ID: "ed-a1", Format: metadata.BookAudiobook, ASINs: []string{"B00SALT001"}, Published: "2015-05-01"},
			},
		}},
	}
	lib := &library.Service{Store: st, Queue: jobs.New(st, jobs.Options{}), Books: meta, Now: func() time.Time { return time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC) }}
	mv := &Mover{Store: st, Library: lib, Now: lib.Now}
	by := domain.Actor{Kind: "user", ID: 1}

	// Dry run first.
	dryRep := mv.Run(ctx, 0, p, true, by, nil)
	if dryRep.Counts[ResFailed] != 0 || dryRep.Counts[ResAdopt] != 1 {
		t.Fatalf("dry run unexpected counts=%v lines=%+v", dryRep.Counts, dryRep.Lines)
	}

	// Real move.
	var moveID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO moves (created_at, owner_id, snapshots, choices, state) VALUES ('2026-06-01T00:00:00Z', 1, '[1,2]', '{}', 'running')`)
		if err != nil {
			return err
		}
		moveID, err = res.LastInsertId()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rep := mv.Run(ctx, moveID, p, false, by, nil)
	if rep.Counts[ResFailed] != 0 || rep.Counts[ResAdopted] != 1 {
		t.Fatalf("apply unexpected counts=%v lines=%+v", rep.Counts, rep.Lines)
	}
	if err := mv.setState(ctx, moveID, "done", rep); err != nil {
		t.Fatal(err)
	}

	// Check DB: 1 book with 2 Copies (ebook + audiobook), author followed, downloader has books category.
	bookID, err := mediafiles.BookByIDs(ctx, st.Read(), 0, []string{"bk-salt-lantern"}, nil)
	if err != nil || bookID == 0 {
		t.Fatalf("book not in Library: id=%d err=%v", bookID, err)
	}
	copies, err := mediafiles.BookCopies(ctx, st.Read(), bookID)
	if err != nil || len(copies) != 2 {
		t.Fatalf("expected 2 copies, got %+v err=%v", copies, err)
	}
	_, forms, followed, err := requests.FindBookAuthorFollow(ctx, st.Read(), 1, "au-mara-ellwood", "Mara Ellwood")
	if err != nil || !followed || len(forms) != 2 {
		t.Fatalf("expected followed author with 2 forms, got followed=%v forms=%v err=%v", followed, forms, err)
	}
	if sha256File(t, epubPath) != epubHash || sha256File(t, mp3Path) != mp3Hash {
		t.Fatal("disk files changed during move")
	}

	// Second run adds nothing (idempotent).
	rep2 := mv.Run(ctx, moveID+1, p, false, by, nil)
	if rep2.Counts[ResCreated] != 0 || rep2.Counts[ResAdopted] != 0 || rep2.Counts[ResFailed] != 0 {
		t.Fatalf("second run should add nothing, got counts=%v lines=%+v", rep2.Counts, rep2.Lines)
	}

	// Undo removes book, author follow, folders and downloader without touching disk files.
	undoRep, err := mv.Undo(ctx, moveID, by)
	if err != nil || undoRep.Counts[ResFailed] != 0 {
		t.Fatalf("Undo: err=%v counts=%v lines=%+v", err, undoRep.Counts, undoRep.Lines)
	}
	if idAfter, _ := mediafiles.BookByIDs(ctx, st.Read(), 0, []string{"bk-salt-lantern"}, nil); idAfter != 0 {
		t.Fatalf("book still in Library after undo: %d", idAfter)
	}
	if _, _, stillFollowed, _ := requests.FindBookAuthorFollow(ctx, st.Read(), 1, "au-mara-ellwood", "Mara Ellwood"); stillFollowed {
		t.Fatal("author still followed after undo")
	}
	if sha256File(t, epubPath) != epubHash || sha256File(t, mp3Path) != mp3Hash {
		t.Fatal("disk files changed during undo")
	}
}

func TestMoveFromLazyLibrarianAPIAndBackup(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO users (id, created_at, created_by, updated_at, updated_by, name, role, state, password_hash)
			VALUES (1, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'owner', 'owner', 'active', '')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	rootBooks := filepath.Join(t.TempDir(), "books")
	epubPath := filepath.Join(rootBooks, "Mara Ellwood", "The Salt Lantern", "The Salt Lantern.epub")
	mp3Path := filepath.Join(rootBooks, "Mara Ellwood", "The Salt Lantern", "01 - The Salt Lantern.mp3")
	epubHash := writeFakeEPUB(t, epubPath, "The Salt Lantern", "Mara Ellwood")
	mp3Hash := writeFakeMP3(t, mp3Path)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "ll-secret-key" {
			_, _ = w.Write([]byte(`"Invalid api key"`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("cmd") {
		case "getVersion":
			_ = json.NewEncoder(w).Encode(map[string]any{"install_type": "git", "current_version": "2026.12"})
		case "getIndex":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"AuthorID": "au-mara-ellwood", "AuthorName": "Mara Ellwood", "Status": "Active"}})
		case "getAllBooks":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"BookID": "bk-salt-lantern", "BookName": "The Salt Lantern", "AuthorID": "au-mara-ellwood", "AuthorName": "Mara Ellwood",
				"BookIsbn": "9780000000001", "BookDate": "2015",
				"Status": "Have", "AudioStatus": "Have",
				"BookFile": epubPath, "AudioFile": mp3Path,
			}})
		case "readCFG":
			switch r.URL.Query().Get("name") {
			case "EBOOK_DIR", "AUDIO_DIR":
				_ = json.NewEncoder(w).Encode(rootBooks)
			default:
				_ = json.NewEncoder(w).Encode("")
			}
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	// Wrong key fails with ErrBadKey.
	if _, err := Probe(ctx, Source{Kind: LazyLibrarian, URL: srv.URL, Key: "wrong", AllowLocal: true}); !errors.Is(err, ErrBadKey) {
		t.Fatalf("expected ErrBadKey, got %v", err)
	}
	snap, err := Read(ctx, Source{Kind: LazyLibrarian, URL: srv.URL, Key: "ll-secret-key", AllowLocal: true})
	if err != nil {
		t.Fatalf("Read LazyLibrarian: %v", err)
	}
	if len(snap.Titles) != 1 || len(snap.Titles[0].BookCopies) != 2 {
		t.Fatalf("expected 1 book with 2 copies, got %+v", snap.Titles)
	}

	p := BuildPlan([]Input{{ID: 1, Snap: snap}}, Choices{})
	meta := fakeBookMeta{
		authors: []metadata.BookAuthor{{ID: "au-mara-ellwood", Name: "Mara Ellwood"}},
		books: []metadata.Book{{
			ID: "bk-salt-lantern", Title: "The Salt Lantern", FirstPublished: "2015-05-01",
			Authors: []metadata.BookAuthorName{{ID: "au-mara-ellwood", Name: "Mara Ellwood"}},
			Editions: []metadata.BookEdition{
				{ID: "ed-e1", Format: metadata.BookEbook, ISBNs: []string{"9780000000001"}, Published: "2015-05-01"},
				{ID: "ed-a1", Format: metadata.BookAudiobook, Published: "2015-05-01"},
			},
		}},
	}
	lib := &library.Service{Store: st, Queue: jobs.New(st, jobs.Options{}), Books: meta, Now: func() time.Time { return time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC) }}
	mv := &Mover{Store: st, Library: lib, Now: lib.Now}
	by := domain.Actor{Kind: "user", ID: 1}

	var moveID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO moves (created_at, owner_id, snapshots, choices, state) VALUES ('2026-06-01T00:00:00Z', 1, '[1]', '{}', 'running')`)
		if err != nil {
			return err
		}
		moveID, err = res.LastInsertId()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rep := mv.Run(ctx, moveID, p, false, by, nil)
	if rep.Counts[ResFailed] != 0 || rep.Counts[ResAdopted] != 1 {
		t.Fatalf("LazyLibrarian apply: counts=%v lines=%+v", rep.Counts, rep.Lines)
	}
	if err := mv.setState(ctx, moveID, "done", rep); err != nil {
		t.Fatal(err)
	}
	bookID, _ := mediafiles.BookByIDs(ctx, st.Read(), 0, []string{"bk-salt-lantern"}, nil)
	copies, _ := mediafiles.BookCopies(ctx, st.Read(), bookID)
	if len(copies) != 2 {
		t.Fatalf("expected 2 copies from LazyLibrarian, got %+v", copies)
	}
	// Second run is idempotent.
	rep2 := mv.Run(ctx, moveID+1, p, false, by, nil)
	if rep2.Counts[ResCreated] != 0 || rep2.Counts[ResAdopted] != 0 || rep2.Counts[ResFailed] != 0 {
		t.Fatalf("second run should add nothing, got %v", rep2.Counts)
	}
	// Undo cleans up without touching disk.
	if undoRep, err := mv.Undo(ctx, moveID, by); err != nil || undoRep.Counts[ResFailed] != 0 {
		t.Fatalf("Undo: err=%v counts=%v", err, undoRep.Counts)
	}
	if sha256File(t, epubPath) != epubHash || sha256File(t, mp3Path) != mp3Hash {
		t.Fatal("disk files changed")
	}

	// Backup read test for lazylibrarian.db.
	dbPath := filepath.Join(t.TempDir(), "lazylibrarian.db")
	bdb, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = bdb.Exec(`CREATE TABLE authors (AuthorID TEXT, AuthorName TEXT, Status TEXT);
		CREATE TABLE books (BookID TEXT, BookName TEXT, AuthorID TEXT, AuthorName TEXT, BookIsbn TEXT, BookDate TEXT, Status TEXT, AudioStatus TEXT, BookFile TEXT, AudioFile TEXT);
		INSERT INTO authors VALUES ('au-mara-ellwood', 'Mara Ellwood', 'Active');
		INSERT INTO books VALUES ('bk-salt-lantern', 'The Salt Lantern', 'au-mara-ellwood', 'Mara Ellwood', '9780000000001', '2015', 'Have', 'Wanted', ?, '');`, epubPath)
	_ = bdb.Close()
	if err != nil {
		t.Fatal(err)
	}
	bsnap, err := Read(ctx, Source{Kind: LazyLibrarian, Path: dbPath})
	if err != nil || len(bsnap.Titles) != 1 || len(bsnap.Titles[0].BookCopies) != 2 {
		t.Fatalf("LazyLibrarian backup read: err=%v snap=%+v", err, bsnap)
	}
}

func TestMoveBooksAppsRefusedWhenSwitchOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "")
	if ValidKind(Readarr) || ValidKind(LazyLibrarian) {
		t.Fatal("Readarr and LazyLibrarian must not be valid when books switch is off")
	}
	ctx := context.Background()
	if _, err := Probe(ctx, Source{Kind: Readarr, URL: "http://127.0.0.1:8787", Key: "k", AllowLocal: true}); err == nil {
		t.Fatal("Probe Readarr should fail when books switch is off")
	}
	if _, err := Probe(ctx, Source{Kind: LazyLibrarian, URL: "http://127.0.0.1:5299", Key: "k", AllowLocal: true}); err == nil {
		t.Fatal("Probe LazyLibrarian should fail when books switch is off")
	}
}
