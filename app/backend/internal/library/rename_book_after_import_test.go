package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestRenameRightAfterBookImportHasNothingToDo(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "test.db"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	libDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(libDir, ".marker"), []byte("ok"), 0o644)

	// Configure a pattern that uses both {narrator} and {edition}.
	ns := mediafiles.NamingDefaults()
	ns.BookFilePattern = "{author} - {book_title} [{narrator}] [{edition}]"
	ns.BookPartPattern = "{book_title} [{narrator}] [{edition}] - Part {part}"
	if err := mediafiles.PutNamingSettings(ctx, st, ns, domain.System); err != nil {
		t.Fatal(err)
	}

	var titleID, drID, ver1ID, slot1ID, ver2ID, slot2ID int64
	err = st.Write(ctx, func(tx *sql.Tx) error {
		lfID, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{
			Path: libDir, Kind: "book", Label: "Books", Health: "ok",
		}, domain.System)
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
		yr := 2015
		lang := "en"
		titleID, err = database.Insert(tx, "titles", &mediafiles.Title{
			Kind: "book", MetadataSource: "holyarrs", Name: "The Salt Lantern", SortName: "salt lantern", Year: &yr,
			OriginalLanguage: &lang, KeepUpToDate: true, NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none",
			WhyAdded: "by_hand", Status: "released", State: "active",
			SourceIDs: map[string]string{"holyarrs": "bk-salt"}, Aliases: []string{}, Genres: []string{}, Tags: []string{}, Artwork: []string{}, MusicTypes: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		auSrc, ed1, ed2 := "holyarrs:au-mara", "holyarrs:ed-imogen", "holyarrs:ed-cast"
		if err := mediafiles.SyncBookTx(ctx, tx, titleID, mediafiles.BookDetails{
			EditionsComplete: true,
			Authors:          []mediafiles.BookAuthor{{SourceID: &auSrc, Name: "Mara Ellwood", SortName: "Ellwood, Mara"}},
			Editions: []mediafiles.BookEdition{
				{SourceID: &ed1, Format: mediafiles.BookAudiobook, Name: "The Salt Lantern", Narrators: []string{"Imogen Vale"}, Preferred: true},
				{SourceID: &ed2, Format: mediafiles.BookAudiobook, Name: "The Salt Lantern (Full Cast)", Narrators: []string{"Oren Pike", "Lucia Marsh"}},
			},
		}, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		eds, err := mediafiles.BookEditions(ctx, tx, titleID)
		if err != nil {
			return err
		}
		var id1, id2 int64
		for _, e := range eds {
			if e.SourceID != nil && *e.SourceID == ed1 {
				id1 = e.ID
			}
			if e.SourceID != nil && *e.SourceID == ed2 {
				id2 = e.ID
			}
		}
		itemID, err := database.Insert(tx, "items", &mediafiles.Item{TitleID: titleID, Kind: "book", KeepUpToDate: true}, domain.System)
		if err != nil {
			return err
		}
		audioPR, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookAudiobook)
		if err != nil {
			return err
		}
		ver1ID, err = database.Insert(tx, "versions", &mediafiles.Version{
			TitleID: titleID, Label: "Audiobook", PickRulesID: audioPR, LibraryFolderID: lfID,
			FolderName: "Mara Ellwood/The Salt Lantern (2015)", KeepUpToDate: true, IsMain: true, AudioLanguages: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, ver1ID, mediafiles.BookAudiobook, &id1, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		slot1ID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itemID, VersionID: ver1ID, State: mediafiles.SlotDownloading}, domain.System)
		if err != nil {
			return err
		}
		ver2ID, err = database.Insert(tx, "versions", &mediafiles.Version{
			TitleID: titleID, Label: "Full Cast", PickRulesID: audioPR, LibraryFolderID: lfID,
			FolderName: "Mara Ellwood/The Salt Lantern (2015)", KeepUpToDate: true, AudioLanguages: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, ver2ID, mediafiles.BookAudiobook, &id2, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		slot2ID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itemID, VersionID: ver2ID, State: mediafiles.SlotDownloading}, domain.System)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	im := &importer.Importer{Store: st}
	addDL := func(slotID int64, dir, extID string) int64 {
		var dlID int64
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			var err error
			dlID, err = database.Insert(tx, "downloads", &domain.Download{
				DownloaderID: drID, ExternalID: extID, SlotIDs: []int64{slotID},
				State: "finished", Progress: 1, SavePath: dir, Category: "books",
			}, domain.System)
			if err != nil {
				return err
			}
			_, err = tx.Exec("UPDATE slots SET state = 'downloading', active_download_id = ? WHERE id = ?", dlID, slotID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return dlID
	}

	// Import single-file narration 1 and 2-part full-cast narration 2.
	dlDir1 := t.TempDir()
	b1 := bookfiles.Book{Title: "The Salt Lantern", Authors: []string{"Mara Ellwood"}, Narrators: []string{"Imogen Vale"}, Seconds: 60}
	if err := os.WriteFile(filepath.Join(dlDir1, "The Salt Lantern.m4b"), bookfiles.Make(".m4b", b1), 0o644); err != nil {
		t.Fatal(err)
	}
	if imp, err := im.Import(ctx, addDL(slot1ID, dlDir1, "salt-v1"), false, domain.System); err != nil || imp.State != "done" {
		t.Fatalf("import v1: state=%v err=%v", imp.State, err)
	}

	dlDir2 := t.TempDir()
	for i := 1; i <= 2; i++ {
		b2 := bookfiles.Book{Title: "Chapter", Album: "The Salt Lantern", Authors: []string{"Mara Ellwood"}, Narrators: []string{"Oren Pike", "Lucia Marsh"}, Track: i, Seconds: 30}
		if err := os.WriteFile(filepath.Join(dlDir2, "Part 0"+string(rune('0'+i))+".mp3"), bookfiles.Make(".mp3", b2), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if imp, err := im.Import(ctx, addDL(slot2ID, dlDir2, "salt-v2"), false, domain.System); err != nil || imp.State != "done" {
		t.Fatalf("import v2: state=%v err=%v", imp.State, err)
	}

	files2, _ := mediafiles.PresentBookFilesOfVersion(ctx, st.Read(), ver2ID)
	if len(files2) != 2 {
		t.Fatalf("expected 2 parts for v2, got %d", len(files2))
	}
	if !strings.Contains(files2[0].RelativePath, "Oren Pike, Lucia Marsh") || !strings.Contains(files2[0].RelativePath, "The Salt Lantern (Full Cast)") {
		t.Fatalf("imported path missing all narrators or edition: %q", files2[0].RelativePath)
	}

	// Rename right after import must have NOTHING to do.
	steps, err := PlanRename(ctx, st.Read(), []int64{titleID})
	if err != nil {
		t.Fatalf("PlanRename: %v", err)
	}
	if len(steps) != 0 {
		t.Fatalf("expected rename right after import to have 0 moves, got %d: %+v", len(steps), steps)
	}
}
