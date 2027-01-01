package importer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func sha256File(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type bookFixture struct {
	st          *database.Store
	im          *Importer
	libDir      string
	drID        int64
	titleID     int64
	ebookVerID  int64
	ebookSlotID int64
	audioVerID  int64
	audioSlotID int64
	importedIDs []int64
}

func seedBookImport(t *testing.T) *bookFixture {
	t.Helper()
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "test.db"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	libDir := t.TempDir()
	// Place a marker so folderThere recognizes the Library folder as mounted.
	_ = os.WriteFile(filepath.Join(libDir, ".marker"), []byte("ok"), 0o644)

	fx := &bookFixture{st: st, libDir: libDir}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		lfID, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{
			Path: libDir, Kind: "book", Label: "Books", Health: "ok",
		}, domain.System)
		if err != nil {
			return err
		}
		yr := 2015
		lang := "en"
		fx.titleID, err = database.Insert(tx, "titles", &mediafiles.Title{
			Kind: "book", MetadataSource: "holyarrs", Name: "The Salt Lantern", SortName: "salt lantern", Year: &yr,
			OriginalLanguage: &lang, KeepUpToDate: true, NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", WhyAdded: "by_hand", Status: "released", State: "active",
			SourceIDs: map[string]string{"holyarrs": "bk-salt"}, Aliases: []string{}, Genres: []string{}, Tags: []string{}, Artwork: []string{}, MusicTypes: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		auSrc, seSrc := "holyarrs:au-mara", "holyarrs:se-lamps"
		pos := 1.0
		if err := mediafiles.SyncBookTx(ctx, tx, fx.titleID, mediafiles.BookDetails{
			EditionsComplete: true,
			Authors:          []mediafiles.BookAuthor{{SourceID: &auSrc, Name: "Mara Ellwood", SortName: "Ellwood, Mara"}},
			Series:           []mediafiles.BookInSeries{{BookSeries: mediafiles.BookSeries{SourceID: &seSrc, Name: "The Tidewater Lamps"}, Place: mediafiles.BookSeriesTitle{Position: "1", SortPosition: &pos, IsMain: true}}},
		}, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		itemID, err := database.Insert(tx, "items", &mediafiles.Item{TitleID: fx.titleID, Kind: "book", KeepUpToDate: true}, domain.System)
		if err != nil {
			return err
		}
		ebookPR, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookEbook)
		if err != nil {
			return err
		}
		audioPR, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookAudiobook)
		if err != nil {
			return err
		}
		// Both forms share the same book folder to prove deleting/upgrading one never touches the other.
		sharedFolder := "Mara Ellwood/The Salt Lantern (2015)"
		fx.ebookVerID, err = database.Insert(tx, "versions", &mediafiles.Version{
			TitleID: fx.titleID, Label: "Ebook", PickRulesID: ebookPR, LibraryFolderID: lfID,
			FolderName: sharedFolder, KeepUpToDate: true, IsMain: true, AudioLanguages: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, fx.ebookVerID, mediafiles.BookEbook, nil, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		fx.ebookSlotID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itemID, VersionID: fx.ebookVerID, State: mediafiles.SlotDownloading}, domain.System)
		if err != nil {
			return err
		}
		fx.audioVerID, err = database.Insert(tx, "versions", &mediafiles.Version{
			TitleID: fx.titleID, Label: "Audiobook", PickRulesID: audioPR, LibraryFolderID: lfID,
			FolderName: sharedFolder, KeepUpToDate: true, IsMain: false, AudioLanguages: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, fx.audioVerID, mediafiles.BookAudiobook, nil, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		fx.audioSlotID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itemID, VersionID: fx.audioVerID, State: mediafiles.SlotDownloading}, domain.System)
		if err != nil {
			return err
		}
		fx.drID, err = database.Insert(tx, "downloaders", &domain.Downloader{
			Name: "Books qBit", Adapter: "qbittorrent", Protocol: "torrent", URL: "http://127.0.0.1:8080",
			Category: "holyarrs", CategoryBooks: "books", Priority: 1, AfterImport: "leave", State: "ok", Writable: true,
			PathMap: []domain.PathMap{}, Tags: []string{}, CategoriesImported: []string{}, VersionCategories: []string{},
		}, domain.System)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	fx.im = &Importer{
		Store: st,
		OnImported: func(_ context.Context, downloadID int64) {
			fx.importedIDs = append(fx.importedIDs, downloadID)
		},
	}
	return fx
}

func (fx *bookFixture) makeDownload(t *testing.T, slotID int64, savePath string, seen []domain.SeenFile) int64 {
	t.Helper()
	var dlID int64
	err := fx.st.Write(context.Background(), func(tx *sql.Tx) error {
		var err error
		dlID, err = database.Insert(tx, "downloads", &domain.Download{
			DownloaderID: fx.drID, ExternalID: fmt.Sprintf("hash-%d-%d", slotID, time.Now().UnixNano()),
			SlotIDs: []int64{slotID}, State: "finished", Progress: 1, SavePath: savePath, FilesSeen: seen, Category: "books",
		}, domain.System)
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE slots SET state = 'downloading', active_download_id = ? WHERE id = ?", dlID, slotID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return dlID
}

func TestImportBookEbookAndMultipartAudiobookAndUpgrade(t *testing.T) {
	ctx := context.Background()
	fx := seedBookImport(t)

	// 1. Ebook import: epub + mobi + cover.jpg -> picks epub (best per Pick rules), hardlinks preserving source, keeps cover.jpg.
	ebookDir := filepath.Join(t.TempDir(), "salt-ebook")
	if err := os.MkdirAll(ebookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	epubSrc := filepath.Join(ebookDir, "The Salt Lantern.epub")
	mobiSrc := filepath.Join(ebookDir, "The Salt Lantern.mobi")
	coverSrc := filepath.Join(ebookDir, "cover.jpg")
	if err := os.WriteFile(epubSrc, bookfiles.Make("epub", bookfiles.SaltLantern), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mobiSrc, bookfiles.Make("mobi", bookfiles.SaltLantern), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(coverSrc, bookfiles.Make("jpg", bookfiles.SaltLantern), 0o644); err != nil {
		t.Fatal(err)
	}
	epubHash := sha256File(t, epubSrc)

	dlE := fx.makeDownload(t, fx.ebookSlotID, ebookDir, nil)
	impE, err := fx.im.Import(ctx, dlE, false, domain.System)
	if err != nil {
		t.Fatalf("ebook import failed: %v", err)
	}
	if impE.State != "done" {
		t.Fatalf("ebook import state = %s, want done", impE.State)
	}
	ebookDst := filepath.Join(fx.libDir, "Mara Ellwood", "The Salt Lantern (2015)", "Mara Ellwood - The Salt Lantern.epub")
	if got := sha256File(t, ebookDst); got != epubHash {
		t.Fatalf("ebook sha256 mismatch: got %s want %s", got, epubHash)
	}
	// Source stayed whole (seeding).
	if got := sha256File(t, epubSrc); got != epubHash {
		t.Fatalf("ebook source changed")
	}
	var slE mediafiles.Slot
	if err := database.Get(ctx, fx.st.Read(), "slots", fx.ebookSlotID, &slE); err != nil {
		t.Fatal(err)
	}
	if slE.State != mediafiles.SlotInLibrary {
		t.Fatalf("ebook slot state = %s, want in_library", slE.State)
	}

	// 2. Multi-file audiobook import (12 parts): natural order 1..12, parent_file_id linked, ONE import_done event, OnImported ONCE.
	audioDir12 := filepath.Join(t.TempDir(), "salt-audio-12")
	if err := os.MkdirAll(audioDir12, 0o755); err != nil {
		t.Fatal(err)
	}
	partHashes := make([]string, 12)
	for i := 1; i <= 12; i++ {
		p := bookfiles.SaltLanternAudio
		p.Album, p.Title, p.Track, p.Seconds = p.Title, fmt.Sprintf("Chapter %d", i), i, 6
		dst := filepath.Join(audioDir12, fmt.Sprintf("The Salt Lantern - %d.mp3", i))
		if err := os.WriteFile(dst, bookfiles.Make("mp3", p), 0o644); err != nil {
			t.Fatal(err)
		}
		partHashes[i-1] = sha256File(t, dst)
	}

	dlA12 := fx.makeDownload(t, fx.audioSlotID, audioDir12, nil)
	impA12, err := fx.im.Import(ctx, dlA12, false, domain.System)
	if err != nil {
		t.Fatalf("12-part audiobook import failed: %v", err)
	}
	if impA12.State != "done" {
		t.Fatalf("12-part audiobook state = %s, want done", impA12.State)
	}
	bf12, err := mediafiles.BookFilesOf(ctx, fx.st.Read(), fx.audioVerID)
	if err != nil {
		t.Fatal(err)
	}
	if len(bf12.Files) != 12 {
		t.Fatalf("expected 12 audiobook files, got %d", len(bf12.Files))
	}
	firstID := bf12.Files[0].ID
	for i, f := range bf12.Files {
		wantRel := fmt.Sprintf("Mara Ellwood/The Salt Lantern (2015)/The Salt Lantern - Part %02d.mp3", i+1)
		if f.RelativePath != wantRel {
			t.Fatalf("part %d path = %q, want %q", i+1, f.RelativePath, wantRel)
		}
		if f.BookPart() != i+1 {
			t.Fatalf("part %d BookPart = %d", i+1, f.BookPart())
		}
		if i == 0 && f.ParentFileID != nil {
			t.Fatalf("part 1 should have nil ParentFileID, got %v", *f.ParentFileID)
		}
		if i > 0 && (f.ParentFileID == nil || *f.ParentFileID != firstID) {
			t.Fatalf("part %d ParentFileID = %v, want %d", i+1, f.ParentFileID, firstID)
		}
		if got := sha256File(t, filepath.Join(fx.libDir, filepath.FromSlash(f.RelativePath))); got != partHashes[i] {
			t.Fatalf("part %d sha256 mismatch", i+1)
		}
	}
	// Verify ONE import_done event for the 12-part audiobook, and OnImported fired once for it.
	evts, err := database.Select[domain.Event](ctx, fx.st.ReadEvents(), "events", "kind = 'import_done' AND download_id = ?", dlA12)
	if err != nil {
		t.Fatal(err)
	}
	if len(evts) != 1 {
		t.Fatalf("expected 1 import_done event for 12-part audiobook, got %d", len(evts))
	}
	if len(fx.importedIDs) != 2 || fx.importedIDs[1] != dlA12 {
		t.Fatalf("OnImported calls = %v, want [%d %d]", fx.importedIDs, dlE, dlA12)
	}

	// 3. Upgrade replacement (Walk E4): 4-part audiobook replaces 12-part audiobook in shared folder ->
	//    12 old parts move to holding folder, BookFilesOf returns only 4 new parts, ebook untouched!
	audioDir4 := filepath.Join(t.TempDir(), "salt-audio-4")
	if err := os.MkdirAll(audioDir4, 0o755); err != nil {
		t.Fatal(err)
	}
	new4Hashes := make([]string, 4)
	for i := 1; i <= 4; i++ {
		p := bookfiles.SaltLanternAudio
		p.Album, p.Title, p.Track, p.Seconds = p.Title, fmt.Sprintf("Disc %d", i), i, 12
		dst := filepath.Join(audioDir4, fmt.Sprintf("The Salt Lantern - Part %02d.mp3", i))
		if err := os.WriteFile(dst, bookfiles.Make("mp3", p), 0o644); err != nil {
			t.Fatal(err)
		}
		new4Hashes[i-1] = sha256File(t, dst)
	}

	dlA4 := fx.makeDownload(t, fx.audioSlotID, audioDir4, nil)
	impA4, err := fx.im.Import(ctx, dlA4, false, domain.System)
	if err != nil {
		t.Fatalf("4-part upgrade failed: %v", err)
	}
	if impA4.State != "done" {
		t.Fatalf("4-part upgrade state = %s, want done", impA4.State)
	}
	bf4, err := mediafiles.BookFilesOf(ctx, fx.st.Read(), fx.audioVerID)
	if err != nil {
		t.Fatal(err)
	}
	if len(bf4.Files) != 4 {
		t.Fatalf("expected 4 audiobook files after upgrade, got %d", len(bf4.Files))
	}
	for i, f := range bf4.Files {
		if got := sha256File(t, filepath.Join(fx.libDir, filepath.FromSlash(f.RelativePath))); got != new4Hashes[i] {
			t.Fatalf("upgraded part %d sha256 mismatch", i+1)
		}
	}
	// Old parts 5..12 must be gone from the book folder and moved to holding folder.
	for i := 5; i <= 12; i++ {
		oldP := filepath.Join(fx.libDir, "Mara Ellwood", "The Salt Lantern (2015)", fmt.Sprintf("The Salt Lantern - Part %02d.mp3", i))
		if _, err := os.Stat(oldP); !os.IsNotExist(err) {
			t.Fatalf("old part %d still in book folder: %s", i, oldP)
		}
	}
	var replacedCount int
	if err := fx.st.Read().QueryRowContext(ctx, "SELECT count(*) FROM files WHERE version_id = ? AND state = 'replaced' AND relative_path LIKE ?", fx.audioVerID, HoldingDir+"/%").Scan(&replacedCount); err != nil {
		t.Fatal(err)
	}
	if replacedCount != 12 {
		t.Fatalf("expected 12 replaced audiobook files in holding folder, got %d", replacedCount)
	}
	// Ebook in the exact same shared folder MUST be completely untouched!
	if got := sha256File(t, ebookDst); got != epubHash {
		t.Fatalf("ebook in shared folder was modified by audiobook upgrade")
	}
}

func TestImportBookRefusalsAndPendingPartsAndReadOnlyRecovery(t *testing.T) {
	ctx := context.Background()
	fx := seedBookImport(t)

	// 1. Form mismatch: EPUB inside an audiobook download -> refused with clear reason.
	wrongFormDir := filepath.Join(t.TempDir(), "epub-for-audio")
	_ = os.MkdirAll(wrongFormDir, 0o755)
	_ = os.WriteFile(filepath.Join(wrongFormDir, "The Salt Lantern.epub"), bookfiles.Make("epub", bookfiles.SaltLantern), 0o644)
	dlWrong := fx.makeDownload(t, fx.audioSlotID, wrongFormDir, nil)
	impWrong, err := fx.im.Import(ctx, dlWrong, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if impWrong.State != "failed" {
		t.Fatalf("wrong form state = %s, want failed", impWrong.State)
	}
	var sl mediafiles.Slot
	_ = database.Get(ctx, fx.st.Read(), "slots", fx.audioSlotID, &sl)
	if sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || !strings.Contains(*sl.LastReason, "holds an ebook, not an audiobook") {
		t.Fatalf("wrong form slot = %s reason = %v", sl.State, sl.LastReason)
	}

	// 2. Video in a book download -> refused.
	videoDir := filepath.Join(t.TempDir(), "video-for-book")
	_ = os.MkdirAll(videoDir, 0o755)
	_ = os.WriteFile(filepath.Join(videoDir, "The.Salt.Lantern.2022.1080p.mkv"), []byte("fake video"), 0o644)
	dlVid := fx.makeDownload(t, fx.ebookSlotID, videoDir, nil)
	impVid, err := fx.im.Import(ctx, dlVid, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if impVid.State != "failed" {
		t.Fatalf("video state = %s, want failed", impVid.State)
	}
	_ = database.Get(ctx, fx.st.Read(), "slots", fx.ebookSlotID, &sl)
	if sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || !strings.Contains(*sl.LastReason, "holds a video, not a book") {
		var r string
		if sl.LastReason != nil {
			r = *sl.LastReason
		}
		t.Fatalf("video slot = %s reason = %q", sl.State, r)
	}

	// 3. Walk E1: 4 of 8 audiobook parts on disk while FilesSeen lists all 8 -> waits as BookPartsPendingWhy, never in_library.
	e1Dir := filepath.Join(t.TempDir(), "partial-8")
	_ = os.MkdirAll(e1Dir, 0o755)
	var seen []domain.SeenFile
	partBytes := make([][]byte, 8)
	for i := 1; i <= 8; i++ {
		p := bookfiles.SaltLanternAudio
		p.Album, p.Title, p.Track, p.Seconds = p.Title, fmt.Sprintf("Chapter %d", i), i, 5
		b := bookfiles.Make("mp3", p)
		partBytes[i-1] = b
		name := fmt.Sprintf("Part %02d.mp3", i)
		seen = append(seen, domain.SeenFile{Name: name, Size: int64(len(b)), Progress: 1})
		if i <= 4 {
			_ = os.WriteFile(filepath.Join(e1Dir, name), b, 0o644)
		}
	}
	dlE1 := fx.makeDownload(t, fx.audioSlotID, e1Dir, seen)
	impE1, err := fx.im.Import(ctx, dlE1, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if impE1.State != "failed" {
		t.Fatalf("partial E1 state = %s, want failed", impE1.State)
	}
	_ = database.Get(ctx, fx.st.Read(), "slots", fx.audioSlotID, &sl)
	if sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || *sl.LastReason != BookPartsPendingWhy || !FilesPending(*sl.LastReason) {
		t.Fatalf("E1 partial slot = %s reason = %v", sl.State, sl.LastReason)
	}
	bfNone, _ := mediafiles.BookFilesOf(ctx, fx.st.Read(), fx.audioVerID)
	if len(bfNone.Files) != 0 {
		t.Fatalf("partial E1 must record 0 files, got %d", len(bfNone.Files))
	}

	// Remaining 4 parts arrive -> retry imports ALL 8 cleanly in one shot!
	for i := 5; i <= 8; i++ {
		_ = os.WriteFile(filepath.Join(e1Dir, fmt.Sprintf("Part %02d.mp3", i)), partBytes[i-1], 0o644)
	}
	_ = fx.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE slots SET state = 'downloading' WHERE id = ?", fx.audioSlotID)
		return err
	})
	impE1Done, err := fx.im.Import(ctx, dlE1, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if impE1Done.State != "done" {
		t.Fatalf("E1 complete state = %s, want done", impE1Done.State)
	}
	bf8, _ := mediafiles.BookFilesOf(ctx, fx.st.Read(), fx.audioVerID)
	if len(bf8.Files) != 8 {
		t.Fatalf("E1 complete expected 8 files, got %d", len(bf8.Files))
	}

	// 4. Walk E3: read-only target directory -> fails cleanly with 0 new files, source whole; once writable -> retry succeeds!
	roDir := filepath.Join(t.TempDir(), "ro-ebook")
	_ = os.MkdirAll(roDir, 0o755)
	roSrc := filepath.Join(roDir, "The Salt Lantern.epub")
	_ = os.WriteFile(roSrc, bookfiles.Make("epub", bookfiles.SaltLantern), 0o644)
	roHash := sha256File(t, roSrc)

	targetDir := filepath.Join(fx.libDir, "Mara Ellwood", "The Salt Lantern (2015)")
	_ = os.MkdirAll(targetDir, 0o755)
	if err := os.Chmod(targetDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(targetDir, 0o755) })

	dlRO := fx.makeDownload(t, fx.ebookSlotID, roDir, nil)
	impRO, err := fx.im.Import(ctx, dlRO, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 { // root ignores chmod 0555
		if impRO.State != "failed" {
			t.Fatalf("read-only import state = %s, want failed", impRO.State)
		}
		bfRO, _ := mediafiles.BookFilesOf(ctx, fx.st.Read(), fx.ebookVerID)
		if len(bfRO.Files) != 0 {
			t.Fatalf("read-only import must record 0 files, got %d", len(bfRO.Files))
		}
		if sha256File(t, roSrc) != roHash {
			t.Fatalf("source was modified on read-only failure")
		}
		// Make writable and retry.
		if err := os.Chmod(targetDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = fx.st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE slots SET state = 'downloading' WHERE id = ?", fx.ebookSlotID)
			return err
		})
		impRO2, err := fx.im.Import(ctx, dlRO, false, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if impRO2.State != "done" {
			t.Fatalf("retry after writable state = %s, want done", impRO2.State)
		}
		bfRO2, _ := mediafiles.BookFilesOf(ctx, fx.st.Read(), fx.ebookVerID)
		if len(bfRO2.Files) != 1 {
			t.Fatalf("expected 1 ebook file after retry, got %d", len(bfRO2.Files))
		}
	}
}

func TestImportBookSharedFolderSingleFileProtectedAndCoverUpgrade(t *testing.T) {
	ctx := context.Background()
	fx := seedBookImport(t)

	// 1. Shared torrent category folder (d.SavePath) holding another seeding book AND
	//    a half-written unrelated torrent (.!qB): FilesSeen scopes cleanly to THIS book!
	sharedDir := filepath.Join(t.TempDir(), "dl-books")
	bookADir := filepath.Join(sharedDir, "Other Book")
	bookBDir := filepath.Join(sharedDir, "Salt Lantern")
	_ = os.MkdirAll(bookADir, 0o755)
	_ = os.MkdirAll(bookBDir, 0o755)
	_ = os.WriteFile(filepath.Join(bookADir, "Other Book.epub"), bookfiles.Make("epub", bookfiles.Book{Title: "Other Book", Authors: []string{"Another Author"}}), 0o644)
	_ = os.WriteFile(filepath.Join(sharedDir, "Partial.epub.!qB"), []byte("broken"), 0o644)
	saltSrc := filepath.Join(bookBDir, "The Salt Lantern.epub")
	saltBytes := bookfiles.Make("epub", bookfiles.SaltLantern)
	_ = os.WriteFile(saltSrc, saltBytes, 0o644)
	oldCoverSrc := filepath.Join(bookBDir, "cover.jpg")
	_ = os.WriteFile(oldCoverSrc, []byte("old-cover-bytes"), 0o644)

	dlShared := fx.makeDownload(t, fx.ebookSlotID, sharedDir, []domain.SeenFile{
		{Name: "Salt Lantern/The Salt Lantern.epub", Size: int64(len(saltBytes))},
		{Name: "Salt Lantern/cover.jpg", Size: int64(len("old-cover-bytes"))},
	})
	impShared, err := fx.im.Import(ctx, dlShared, false, domain.System)
	if err != nil || impShared.State != "done" {
		t.Fatalf("shared folder import failed: imp=%+v err=%v", impShared, err)
	}
	coverDst := filepath.Join(fx.libDir, "Mara Ellwood", "The Salt Lantern (2015)", "cover.jpg")
	if got, _ := os.ReadFile(coverDst); string(got) != "old-cover-bytes" {
		t.Fatalf("initial cover.jpg = %q, want old-cover-bytes", got)
	}

	// 2. Upgrading a book with a new cover.jpg replaces the old cover cleanly instead of losing it!
	upgDir := filepath.Join(t.TempDir(), "salt-upg")
	_ = os.MkdirAll(upgDir, 0o755)
	upgSrc := filepath.Join(upgDir, "The Salt Lantern.epub")
	_ = os.WriteFile(upgSrc, saltBytes, 0o644)
	_ = os.WriteFile(filepath.Join(upgDir, "cover.jpg"), []byte("new-cover-bytes"), 0o644)
	dlUpg := fx.makeDownload(t, fx.ebookSlotID, upgDir, nil)
	impUpg, err := fx.im.Import(ctx, dlUpg, false, domain.System)
	if err != nil || impUpg.State != "done" {
		t.Fatalf("upgrade with cover failed: imp=%+v err=%v", impUpg, err)
	}
	if got, _ := os.ReadFile(coverDst); string(got) != "new-cover-bytes" {
		t.Fatalf("upgraded cover.jpg = %q, want new-cover-bytes", got)
	}

	// 3. Protected copy must NOT be overwritten on upgrade!
	if err := fx.st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE files SET protected = 1 WHERE version_id = ? AND state = 'present'", fx.ebookVerID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	dlProt := fx.makeDownload(t, fx.ebookSlotID, upgDir, nil)
	impProt, err := fx.im.Import(ctx, dlProt, false, domain.System)
	if err != nil || impProt.State != "failed" {
		t.Fatalf("protected upgrade should refuse, got imp=%+v err=%v", impProt, err)
	}
	var sl mediafiles.Slot
	_ = database.Get(ctx, fx.st.Read(), "slots", fx.ebookSlotID, &sl)
	if sl.LastReason == nil || !strings.Contains(*sl.LastReason, "protected") {
		t.Fatalf("protected refusal reason = %v", sl.LastReason)
	}

	// 4. Single-file SavePath (d.SavePath pointing directly at one .m4b file) works without ENOTDIR!
	singleFile := filepath.Join(t.TempDir(), "The Salt Lantern.m4b")
	_ = os.WriteFile(singleFile, bookfiles.Make("m4b", bookfiles.SaltLanternAudio), 0o644)
	dlSingle := fx.makeDownload(t, fx.audioSlotID, singleFile, nil)
	impSingle, err := fx.im.Import(ctx, dlSingle, false, domain.System)
	if err != nil || impSingle.State != "done" {
		t.Fatalf("single-file SavePath import failed: imp=%+v err=%v", impSingle, err)
	}
}
