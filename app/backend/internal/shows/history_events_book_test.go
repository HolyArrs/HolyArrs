package shows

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

func TestBookHistoryFormAndSwitchOffHiding(t *testing.T) {
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	// Seed a book with ONLY ONE copy (Audiobook) so versions < 2, plus a movie.
	var bookID, audioSlotID, movieID int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		lfID, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{
			Path: t.TempDir(), Kind: "book", Label: "Books", Health: "ok",
		}, domain.System)
		if err != nil {
			return err
		}
		yr := 2015
		bookID, err = database.Insert(tx, "titles", &mediafiles.Title{
			Kind: "book", MetadataSource: "holyarrs", Name: "The Salt Lantern", SortName: "salt lantern", Year: &yr,
			KeepUpToDate: true, NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", WhyAdded: "by_hand",
			Status: "released", State: "active", SourceIDs: map[string]string{"holyarrs": "bk-salt"},
			Aliases: []string{}, Genres: []string{}, Tags: []string{}, Artwork: []string{}, MusicTypes: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		itID, err := database.Insert(tx, "items", &mediafiles.Item{TitleID: bookID, Kind: "book", KeepUpToDate: true}, domain.System)
		if err != nil {
			return err
		}
		prID, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookAudiobook)
		if err != nil {
			return err
		}
		vID, err := database.Insert(tx, "versions", &mediafiles.Version{
			TitleID: bookID, Label: "Audiobook", PickRulesID: prID, LibraryFolderID: lfID,
			FolderName: "Mara Ellwood/The Salt Lantern (2015)", KeepUpToDate: true, IsMain: true, AudioLanguages: []string{},
		}, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, vID, mediafiles.BookAudiobook, nil, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		audioSlotID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itID, VersionID: vID, State: mediafiles.SlotDownloading}, domain.System)
		if err != nil {
			return err
		}
		movieID, err = database.Insert(tx, "titles", &mediafiles.Title{
			Kind: "movie", MetadataSource: "tmdb", Name: "Heat", SortName: "heat", Year: &yr,
			KeepUpToDate: true, NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", WhyAdded: "by_hand",
			Status: "released", State: "active", SourceIDs: map[string]string{"tmdb": "949"},
			Aliases: []string{}, Genres: []string{}, Tags: []string{}, Artwork: []string{}, MusicTypes: []string{},
		}, domain.System)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	dlID := int64(9)
	for _, ev := range []*domain.Event{
		{Actor: domain.System, Kind: "download_sent", TitleID: &bookID, SlotID: &audioSlotID, DownloadID: &dlID, Summary: "Sent audiobook"},
		{Actor: domain.System, Kind: "import_done", TitleID: &bookID, SlotID: &audioSlotID, DownloadID: &dlID, Summary: "Import done: audiobook (80 parts)", Data: map[string]any{"book_format": "audiobook", "parts": 80}},
		{Actor: domain.System, Kind: "title_added", TitleID: &movieID, Summary: "Added Heat"},
	} {
		if err := s.AddEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}

	// Books ON: book events appear and carry Version "Audiobook" even though the book only has 1 copy.
	t.Setenv("HOLYARRS_FLAGS", "books")
	rec := httptest.NewRecorder()
	ListEvents(s, nil)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/events", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Events []EventView `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var sawGrab, sawImport bool
	for _, e := range body.Events {
		if e.TitleID != nil && *e.TitleID == bookID {
			if e.Version != "Audiobook" {
				t.Errorf("event %s version = %q, want Audiobook", e.Kind, e.Version)
			}
			if e.Kind == "download_sent" {
				sawGrab = true
			}
			if e.Kind == "import_done" {
				sawImport = true
			}
		}
	}
	if !sawGrab || !sawImport {
		t.Fatalf("missing book events when books on: grab=%v import=%v", sawGrab, sawImport)
	}

	// Books OFF: book events are hidden, movie event stays.
	t.Setenv("HOLYARRS_FLAGS", "")
	recOff := httptest.NewRecorder()
	ListEvents(s, nil)(recOff, httptest.NewRequest(http.MethodGet, "/api/v1/events", nil))
	var offBody struct {
		Events []EventView `json:"events"`
	}
	if err := json.Unmarshal(recOff.Body.Bytes(), &offBody); err != nil {
		t.Fatal(err)
	}
	if len(offBody.Events) != 1 || offBody.Events[0].TitleName != "Heat" {
		t.Fatalf("with books off, expected only Heat event, got %+v", offBody.Events)
	}
}
