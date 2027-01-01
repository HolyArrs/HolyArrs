package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func bookWorld(t *testing.T, s *database.Store) (titleID, ebookSlotID, audioSlotID int64) {
	t.Helper()
	ctx := context.Background()
	err := s.Write(ctx, func(tx *sql.Tx) error {
		yr := 2015
		ti := &mediafiles.Title{
			Kind: "book", GateDriver: "none", Name: "The Salt Lantern", SortName: "salt lantern", Year: &yr,
			MetadataSource: "holyarrs", NewPartsPolicy: "all", ReleaseGate: "released", WhyAdded: "by_hand",
			Status: "released", State: "active", SourceIDs: map[string]string{"holyarrs": "bk-salt"},
			Aliases: []string{}, Genres: []string{}, Tags: []string{}, Artwork: []string{}, MusicTypes: []string{},
		}
		var err error
		if titleID, err = database.Insert(tx, "titles", ti, domain.System); err != nil {
			return err
		}
		auSrc := "holyarrs:au-mara"
		if err := mediafiles.SyncBookTx(ctx, tx, titleID, mediafiles.BookDetails{
			EditionsComplete: true,
			Authors:          []mediafiles.BookAuthor{{SourceID: &auSrc, Name: "Mara Ellwood", SortName: "Ellwood, Mara"}},
		}, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO library_folders (path, kind, label, created_at, created_by, updated_at, updated_by) VALUES ('/books', 'book', 'Books', '', '{}', '', '{}')`)
		if err != nil {
			return err
		}
		lf, _ := res.LastInsertId()
		it := &mediafiles.Item{TitleID: titleID, Kind: "book", KeepUpToDate: true, SourceIDs: map[string]string{}}
		if _, err := database.Insert(tx, "items", it, domain.System); err != nil {
			return err
		}
		ePR, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookEbook)
		if err != nil {
			return err
		}
		aPR, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookAudiobook)
		if err != nil {
			return err
		}
		vE := &mediafiles.Version{TitleID: titleID, Label: "Ebook", PickRulesID: ePR, LibraryFolderID: lf, FolderName: "Mara Ellwood/The Salt Lantern (2015)", KeepUpToDate: true, IsMain: true, AudioLanguages: []string{}}
		if _, err := database.Insert(tx, "versions", vE, domain.System); err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, vE.ID, mediafiles.BookEbook, nil, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		slE := &mediafiles.Slot{ItemID: it.ID, VersionID: vE.ID, State: mediafiles.SlotDownloading}
		if ebookSlotID, err = database.Insert(tx, "slots", slE, domain.System); err != nil {
			return err
		}
		vA := &mediafiles.Version{TitleID: titleID, Label: "Audiobook", PickRulesID: aPR, LibraryFolderID: lf, FolderName: "Mara Ellwood/The Salt Lantern (2015) [Audiobook]", KeepUpToDate: true, IsMain: false, AudioLanguages: []string{}}
		if _, err := database.Insert(tx, "versions", vA, domain.System); err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, vA.ID, mediafiles.BookAudiobook, nil, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		slA := &mediafiles.Slot{ItemID: it.ID, VersionID: vA.ID, State: mediafiles.SlotDownloading}
		if audioSlotID, err = database.Insert(tx, "slots", slA, domain.System); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return titleID, ebookSlotID, audioSlotID
}

func TestBookAlertsGrabbedImportedFailedAndSwitchOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	s, v := open(t)
	ctx := context.Background()
	snd := &Sender{Store: s, Vault: v, Backoff: []time.Duration{}}
	tid, ebookSlot, audioSlot := bookWorld(t, s)

	// Even with pack_alerts=each, an 80-part audiobook produces ONE imported alert.
	if err := SaveSettings(ctx, s, Settings{PackAlerts: PackEach, EachLimit: 10}, domain.System); err != nil {
		t.Fatal(err)
	}

	dl := int64(7)
	grab := domain.Event{Kind: "download_sent", TitleID: &tid, SlotID: &ebookSlot, DownloadID: &dl,
		Summary: "Sent Mara Ellwood - The Salt Lantern (2015) [EPUB] to Books qBit"}
	ms := snd.MessagesFor(ctx, grab)
	if len(ms) != 1 || ms[0].Subject != "Sent to download: Mara Ellwood – The Salt Lantern (Ebook)" || ms[0].Book == nil || ms[0].Book.Format != "ebook" || ms[0].Book.Author != "Mara Ellwood" {
		t.Fatalf("grabbed ebook alert = %+v", ms)
	}

	imp := domain.Event{Kind: "import_done", TitleID: &tid, SlotID: &audioSlot, DownloadID: &dl,
		Summary: "Import done: audiobook (80 parts) placed by hard link",
		Data:    map[string]any{"book_format": "audiobook", "parts": 80, "size_bytes": int64(480 << 20)}}
	ms = snd.MessagesFor(ctx, imp)
	if len(ms) != 1 {
		t.Fatalf("expected 1 imported alert for 80-part audiobook, got %d", len(ms))
	}
	if ms[0].Subject != "In the Library: Mara Ellwood – The Salt Lantern (Audiobook)" || ms[0].Book == nil || ms[0].Book.Format != "audiobook" {
		t.Fatalf("imported audiobook alert = %+v", ms[0])
	}

	upg := domain.Event{Kind: "import_done", TitleID: &tid, SlotID: &audioSlot, DownloadID: &dl,
		Summary: "Import done: audiobook (12 parts) placed by hard link",
		Data:    map[string]any{"book_format": "audiobook", "parts": 12, "upgraded": true, "old_size": int64(480 << 20), "new_size": int64(960 << 20)}}
	ms = snd.MessagesFor(ctx, upg)
	if len(ms) != 1 || ms[0].Subject != "Upgraded: Mara Ellwood – The Salt Lantern (Audiobook)" || !strings.Contains(ms[0].Text, "480 MB → 960 MB") {
		t.Fatalf("upgraded audiobook alert = %+v", ms)
	}

	failEv := domain.Event{Kind: "download_failed", TitleID: &tid, SlotID: &audioSlot, DownloadID: &dl,
		Summary: "Download failed", Data: map[string]any{"reason": "archive is locked with a password"}}
	ms = snd.MessagesFor(ctx, failEv)
	if len(ms) != 1 || ms[0].Subject != "Download failed: Mara Ellwood – The Salt Lantern (Audiobook)" || !strings.Contains(ms[0].Text, "password") {
		t.Fatalf("failed audiobook alert = %+v", ms)
	}

	// Discord webhook receives ONE embed with the book subject.
	var discordPosts []map[string]any
	discordSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		discordPosts = append(discordPosts, body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer discordSrv.Close()
	allowLocal := true
	if _, err := Add(ctx, s, v, Input{
		Name: "Book Discord", Kind: "discord", URL: discordSrv.URL, AllowLocal: &allowLocal,
		Moments: []string{MomentGrab, MomentImport, MomentDownloadFailed},
	}, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := snd.Send(ctx, snd.MessagesFor(ctx, imp)[0]); err != nil {
		t.Fatalf("send discord book alert: %v", err)
	}
	if len(discordPosts) != 1 {
		t.Fatalf("expected 1 Discord post for 80-part audiobook, got %d", len(discordPosts))
	}
	embeds, _ := discordPosts[0]["embeds"].([]any)
	firstEmbed, _ := embeds[0].(map[string]any)
	if firstEmbed["title"] != "In the Library: Mara Ellwood – The Salt Lantern (Audiobook)" {
		t.Fatalf("discord embed title = %v", firstEmbed["title"])
	}

	// Webhook payload carries Book struct cleanly.
	p := payloadOf(snd.MessagesFor(ctx, imp)[0])
	if p.Book == nil || p.Book.Name != "The Salt Lantern" || p.Book.Author != "Mara Ellwood" || p.Book.Format != "audiobook" {
		t.Fatalf("webhook payload book = %+v", p.Book)
	}

	// With the books switch OFF, book events, direct Send, book folder events, and PluginReplay stay silent.
	t.Setenv("HOLYARRS_FLAGS", "")
	for _, ev := range []domain.Event{grab, imp, failEv} {
		if got := snd.MessagesFor(ctx, ev); len(got) != 0 {
			t.Errorf("with books off, event %s produced alert: %+v", ev.Kind, got)
		}
	}
	folderEv := domain.Event{Kind: domain.EventFolderUnreachable, Summary: "Library folder Books: gone", Data: map[string]any{"kind": "book"}}
	if !snd.isHiddenBook(ctx, folderEv) {
		t.Errorf("expected book folder event to be hidden when books switch is off")
	}
	beforeOff := len(discordPosts)
	if err := snd.Send(ctx, Message{Moment: MomentImport, Subject: "Direct book", TitleID: tid}); err != nil {
		t.Fatalf("direct Send with books off: %v", err)
	}
	if len(discordPosts) != beforeOff {
		t.Errorf("direct Send delivered book alert while books switch was off")
	}
	if err := s.AddEvent(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	if replayed := snd.PluginReplay(ctx, []string{"library.import"}, 0, 50); len(replayed) != 0 {
		t.Errorf("PluginReplay leaked book events while books switch was off: %+v", replayed)
	}
}
