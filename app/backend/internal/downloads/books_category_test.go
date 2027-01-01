package downloads

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestDownloaderBooksCategoryAndSwitchOffHiding(t *testing.T) {
	ctx := context.Background()
	w, _ := setup(t)
	st := w.s

	// 1. CategoryFor("book") uses CategoryBooks when set, else falls back to Category.
	d := domain.Downloader{Category: "holyarrs", CategoryBooks: "books"}
	if got := d.CategoryFor("book"); got != "books" {
		t.Fatalf("CategoryFor(book) = %q, want books", got)
	}
	d.CategoryBooks = ""
	if got := d.CategoryFor("book"); got != "holyarrs" {
		t.Fatalf("CategoryFor(book) fallback = %q, want holyarrs", got)
	}

	// 2. CategoryPicks only picks books when the books switch is on.
	have := []string{"movies", "tv", "music", "books"}
	t.Setenv("HOLYARRS_FLAGS", "")
	if p := CategoryPicks(d, have); p["book"] != "" {
		t.Fatalf("with books off, CategoryPicks picked book=%q", p["book"])
	}
	t.Setenv("HOLYARRS_FLAGS", "books")
	if p := CategoryPicks(d, have); p["book"] != "books" {
		t.Fatalf("with books on, CategoryPicks picked book=%q, want books", p["book"])
	}

	// 3. Seed a book title, author, audiobook version/slot, downloader, and active download.
	var dlID, drID, titleID, slotID int64
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		lfID, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{
			Path: t.TempDir(), Kind: "book", Label: "Books", Health: "ok",
		}, domain.System)
		if err != nil {
			return err
		}
		yr := 2015
		titleID, err = database.Insert(tx, "titles", &mediafiles.Title{
			Kind: "book", MetadataSource: "holyarrs", Name: "The Salt Lantern", SortName: "salt lantern", Year: &yr,
			KeepUpToDate: true, NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", WhyAdded: "by_hand", Status: "released", State: "active",
			SourceIDs: map[string]string{"holyarrs": "bk-salt"}, Aliases: []string{}, Genres: []string{}, Tags: []string{}, Artwork: []string{}, MusicTypes: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		auSrc := "holyarrs:au-mara"
		if err := mediafiles.SyncBookTx(ctx, tx, titleID, mediafiles.BookDetails{
			EditionsComplete: true,
			Authors:          []mediafiles.BookAuthor{{SourceID: &auSrc, Name: "Mara Ellwood", SortName: "Ellwood, Mara"}},
		}, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		itemID, err := database.Insert(tx, "items", &mediafiles.Item{TitleID: titleID, Kind: "book", KeepUpToDate: true}, domain.System)
		if err != nil {
			return err
		}
		prID, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookAudiobook)
		if err != nil {
			return err
		}
		vID, err := database.Insert(tx, "versions", &mediafiles.Version{
			TitleID: titleID, Label: "Audiobook", PickRulesID: prID, LibraryFolderID: lfID,
			FolderName: "Mara Ellwood/The Salt Lantern (2015)", KeepUpToDate: true, IsMain: true, AudioLanguages: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, vID, mediafiles.BookAudiobook, nil, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		slotID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itemID, VersionID: vID, State: mediafiles.SlotDownloading}, domain.System)
		if err != nil {
			return err
		}
		drID, err = database.Insert(tx, "downloaders", &domain.Downloader{
			Name: "Books qBit", Adapter: "qbittorrent", Protocol: "torrent", URL: "http://127.0.0.1:8080",
			Category: "holyarrs", CategoryBooks: "books", Priority: 1, AfterImport: "leave", State: "ok", Writable: true,
			PathMap: []domain.PathMap{}, Tags: []string{}, CategoriesImported: []string{}, VersionCategories: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		dlID, err = database.Insert(tx, "downloads", &domain.Download{
			DownloaderID: drID, ExternalID: hash, SlotIDs: []int64{slotID}, State: "downloading", Progress: 0.4, Category: "books",
		}, domain.System)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE slots SET active_download_id = ? WHERE id = ?", dlID, slotID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	web := &Web{Store: st}

	// 4. With books switch ON, DownloadsView names book, author and form.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/downloads/view", nil)
	rec := httptest.NewRecorder()
	web.DownloadsView(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DownloadsView status %d: %s", rec.Code, rec.Body.String())
	}
	var view struct {
		Downloads []DownloadRow `json:"downloads"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Downloads) != 1 {
		t.Fatalf("expected 1 book download row, got %d", len(view.Downloads))
	}
	row := view.Downloads[0]
	if row.Kind != "book" || row.Title != "The Salt Lantern" || row.Author != "Mara Ellwood" || row.BookFormat != "audiobook" || row.Version != "Audiobook" {
		t.Fatalf("unexpected book queue row: %+v", row)
	}

	// 5. With books switch OFF:
	//    - DownloadsView omits the book row
	//    - knownTitles hides the client row still sitting in the Downloader
	//    - DownloaderView omits category_books without losing it in DB
	t.Setenv("HOLYARRS_FLAGS", "")
	recOff := httptest.NewRecorder()
	web.DownloadsView(recOff, httptest.NewRequest(http.MethodGet, "/api/v1/downloads/view", nil))
	var viewOff struct {
		Downloads []DownloadRow `json:"downloads"`
	}
	if err := json.Unmarshal(recOff.Body.Bytes(), &viewOff); err != nil {
		t.Fatal(err)
	}
	if len(viewOff.Downloads) != 0 {
		t.Fatalf("with books off, expected 0 rows, got %+v", viewOff.Downloads)
	}

	clientRows := []DownloadRow{{Hash: hash, DownloaderID: drID, Outside: true, Name: "Mara Ellwood - The Salt Lantern [M4B]"}}
	gone := web.knownTitles(ctx, drID, clientRows)
	kept := goneRows(clientRows, gone)
	if !gone[hash] || len(kept) != 0 {
		t.Fatalf("with books off, knownTitles should hide book job in client; gone=%v kept=%+v", gone, kept)
	}

	var savedDr domain.Downloader
	if err := database.Get(ctx, st.Read(), "downloaders", drID, &savedDr); err != nil {
		t.Fatal(err)
	}
	dvOff := downloaderView(savedDr, 0)
	if dvOff.CategoryBooks != "" {
		t.Fatalf("with books off, DownloaderView.CategoryBooks = %q, want empty", dvOff.CategoryBooks)
	}
	// Editing Downloader with books off must preserve saved category_books and category_after_import_books.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE downloaders SET category_after_import_books = 'books-done' WHERE id = ?`, drID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	moviesDone := "movies-done"
	if _, err := Change(ctx, st, nil, drID, Input{Name: "Books qBit", Adapter: "qbittorrent", URL: "http://127.0.0.1:8080", CategoryAfterImportMovies: &moviesDone}, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := database.Get(ctx, st.Read(), "downloaders", drID, &savedDr); err != nil {
		t.Fatal(err)
	}
	if savedDr.CategoryBooks != "books" || savedDr.CategoryAfterImportBooks != "books-done" {
		t.Fatalf("editing Downloader with books off lost book categories: got %q / %q", savedDr.CategoryBooks, savedDr.CategoryAfterImportBooks)
	}
	// Editing category_after_import to match the hidden category_books must NOT fail with ErrAfterImportSame while books is off.
	afterBooksName := "books"
	if _, err := Change(ctx, st, nil, drID, Input{Name: "Books qBit", Adapter: "qbittorrent", URL: "http://127.0.0.1:8080", CategoryAfterImport: &afterBooksName}, domain.System); err != nil {
		t.Fatalf("hidden category_books blocked Downloader edit while books off: %v", err)
	}
}
