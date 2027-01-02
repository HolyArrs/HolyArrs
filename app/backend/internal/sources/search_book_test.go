package sources

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func seedBook(t *testing.T, st *database.Store) (titleID, ebookSlotID, audioSlotID int64) {
	t.Helper()
	ctx := context.Background()
	var lfID int64
	err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		lfID, err = database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{
			Path: t.TempDir(), Kind: "book", Label: "Books", Health: "ok",
		}, domain.System)
		if err != nil {
			return err
		}
		yr := 2015
		lang := "en"
		title := &mediafiles.Title{
			Kind: "book", MetadataSource: "holyarrs", Name: "The Salt Lantern", SortName: "salt lantern", Year: &yr,
			OriginalLanguage: &lang, KeepUpToDate: true, NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", WhyAdded: "by_hand", Status: "released", State: "active",
			SourceIDs: map[string]string{"holyarrs": "bk-salt-lantern"}, Aliases: []string{}, Genres: []string{}, Tags: []string{}, Artwork: []string{}, MusicTypes: []string{},
		}
		if titleID, err = database.Insert(tx, "titles", title, domain.System); err != nil {
			return err
		}
		item := &mediafiles.Item{TitleID: titleID, Kind: "book", KeepUpToDate: true}
		itemID, err := database.Insert(tx, "items", item, domain.System)
		if err != nil {
			return err
		}
		no := false
		length := 13*3_600_000 + 1_260_000
		ebookDate := time.Date(2015, 3, 10, 0, 0, 0, 0, time.UTC)
		audioDate := time.Date(2015, 9, 1, 0, 0, 0, 0, time.UTC)
		edSrcE, edSrcA, auSrc, seSrc := "holyarrs:ed-e", "holyarrs:ed-a", "holyarrs:au-1", "holyarrs:se-1"
		pos := 1.0
		if err := mediafiles.SyncBookTx(ctx, tx, titleID, mediafiles.BookDetails{
			EditionsComplete: true,
			Authors:          []mediafiles.BookAuthor{{SourceID: &auSrc, Name: "Mara Ellwood", SortName: "Ellwood, Mara"}},
			Series:           []mediafiles.BookInSeries{{BookSeries: mediafiles.BookSeries{SourceID: &seSrc, Name: "The Tidewater Lamps"}, Place: mediafiles.BookSeriesTitle{Position: "1", SortPosition: &pos, IsMain: true}}},
			Editions: []mediafiles.BookEdition{
				{Format: mediafiles.BookEbook, SourceID: &edSrcE, Name: "The Salt Lantern", Language: "en", ReleaseDate: &ebookDate, ISBNs: []string{"9780001100015"}, Preferred: true},
				{Format: mediafiles.BookAudiobook, SourceID: &edSrcA, Name: "The Salt Lantern", Language: "en", ReleaseDate: &audioDate, Narrators: []string{"Imogen Vale"}, Abridged: &no, Production: "one_reader", LengthMS: &length, Preferred: true},
			},
		}, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		editions, err := mediafiles.BookEditions(ctx, tx, titleID)
		if err != nil {
			return err
		}
		var audioEdID int64
		for _, e := range editions {
			if e.Format == mediafiles.BookAudiobook {
				audioEdID = e.ID
			}
		}
		ebookPR, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookEbook)
		if err != nil {
			return err
		}
		audioPR, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookAudiobook)
		if err != nil {
			return err
		}
		vE := &mediafiles.Version{TitleID: titleID, Label: "Ebook", PickRulesID: ebookPR, LibraryFolderID: lfID, FolderName: "Mara Ellwood/The Salt Lantern (2015)", KeepUpToDate: true, IsMain: true, AudioLanguages: []string{}}
		vEID, err := database.Insert(tx, "versions", vE, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, vEID, mediafiles.BookEbook, nil, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		ebookSlotID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itemID, VersionID: vEID, State: mediafiles.SlotWanted}, domain.System)
		if err != nil {
			return err
		}
		vA := &mediafiles.Version{TitleID: titleID, Label: "Audiobook", PickRulesID: audioPR, LibraryFolderID: lfID, FolderName: "Mara Ellwood/The Salt Lantern (2015) [Audiobook]", KeepUpToDate: true, IsMain: false, AudioLanguages: []string{}}
		vAID, err := database.Insert(tx, "versions", vA, domain.System)
		if err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, vAID, mediafiles.BookAudiobook, &audioEdID, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		audioSlotID, err = database.Insert(tx, "slots", &mediafiles.Slot{ItemID: itemID, VersionID: vAID, State: mediafiles.SlotWanted}, domain.System)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return titleID, ebookSlotID, audioSlotID
}

func TestSearchBookAndChoose(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("t") == "caps" {
			_, _ = w.Write([]byte(`<caps><searching><search available="yes" supportedParams="q"/><book-search available="yes" supportedParams="q,author,title,isbn"/></searching><categories><category id="7000"><subcat id="7020"/></category><category id="3000"><subcat id="3030"/></category></categories></caps>`))
			return
		}
		queries = append(queries, r.URL.RawQuery)
		cat := q.Get("cat")
		var items string
		switch {
		case strings.Contains(cat, "3030"):
			items = `<item><title>Mara Ellwood - The Salt Lantern (The Tidewater Lamps, Book 1) - Unabridged - Read by Imogen Vale [M4B 128kbps]</title><guid>a1</guid><pubDate>Sun, 04 Oct 2015 08:00:00 +0000</pubDate><enclosure url="http://127.0.0.1/a1.torrent" length="768960000" type="application/x-bittorrent"/><torznab:attr name="seeders" value="31"/></item>` +
				`<item><title>Mara Ellwood - The Salt Lantern (Abridged) - Read by Imogen Vale [M4B 128kbps]</title><guid>a2</guid><pubDate>Mon, 05 Oct 2015 08:00:00 +0000</pubDate><enclosure url="http://127.0.0.1/a2.torrent" length="288000000" type="application/x-bittorrent"/><torznab:attr name="seeders" value="66"/></item>` +
				`<item><title>Mara Ellwood - The Salt Lantern [Dramatized Adaptation] [MP3 192kbps]</title><guid>a3</guid><pubDate>Tue, 08 Mar 2022 08:00:00 +0000</pubDate><enclosure url="http://127.0.0.1/a3.torrent" length="518400000" type="application/x-bittorrent"/><torznab:attr name="seeders" value="22"/></item>`
		case strings.Contains(cat, "7020"):
			items = `<item><title>Mara Ellwood - The Salt Lantern (2015) [EPUB]</title><guid>e1</guid><pubDate>Thu, 02 Apr 2015 08:00:00 +0000</pubDate><enclosure url="http://127.0.0.1/e1.torrent" length="2100000" type="application/x-bittorrent"/><torznab:attr name="seeders" value="24"/></item>` +
				`<item><title>Hollis Grane - The Salt Lantern (2008) [EPUB]</title><guid>e2</guid><pubDate>Mon, 11 May 2015 08:00:00 +0000</pubDate><enclosure url="http://127.0.0.1/e2.torrent" length="1400000" type="application/x-bittorrent"/><torznab:attr name="seeders" value="40"/></item>`
		}
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>%s</channel></rss>`, items)
	}))
	defer srv.Close()

	fx := seed(t, srv.URL)
	st := fx.s
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE sources SET kinds = '["movie","book"]' WHERE id = ?`, fx.srcID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, ebookSlot, audioSlot := seedBook(t, st)
	var chosenSlot, chosenRel int64
	s := &Searcher{Store: st, OnChosen: func(_ context.Context, slotID, releaseID int64) {
		chosenSlot, chosenRel = slotID, releaseID
	}}
	q := jobs.New(st, jobs.Options{Workers: 1, BaseBackoff: time.Hour, PollInterval: 5 * time.Millisecond})
	q.Handle(jobs.KindSearchSlot, s.Handle)
	if err := q.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer q.Stop()

	run := func(slotID int64, choose bool) domain.Job {
		t.Helper()
		id, _, err := q.Enqueue(context.Background(), jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: slotID}, map[string]any{"by_hand": true, "choose": choose}, "", domain.System)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			var j domain.Job
			if err := database.Get(context.Background(), st.Read(), "jobs", id, &j); err != nil {
				t.Fatal(err)
			}
			if j.State == "done" || j.State == "failed" {
				if j.State == "failed" {
					t.Fatalf("job failed for slot %d: %+v", slotID, j.Error)
				}
				return j
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("job timed out for slot %d", slotID)
		return domain.Job{}
	}

	// Choose a release (choose=false) for ebook and audiobook.
	run(ebookSlot, false)
	run(audioSlot, false)

	// Verify book categories 7020 and 3030 were sent, never movie/music categories.
	joined := strings.Join(queries, "\n")
	if !strings.Contains(joined, "cat=7020") || !strings.Contains(joined, "cat=3030") {
		t.Fatalf("expected cat=7020 and cat=3030 in queries:\n%s", joined)
	}
	if strings.Contains(joined, "cat=2000") || strings.Contains(joined, "cat=3000") {
		t.Fatalf("unexpected non-book category in queries:\n%s", joined)
	}

	rels, err := database.Select[domain.Release](context.Background(), st.Read(), "releases", "1=1 ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) < 5 {
		t.Fatalf("expected 5 stored book releases, got %d", len(rels))
	}
	var bestAudioID int64
	for _, r := range rels {
		if r.Verdict["book"] != true {
			t.Errorf("release %q missing verdict.book=true", r.Name)
		}
		passed, _ := r.Verdict["passed"].(bool)
		switch {
		case strings.Contains(r.Name, "Unabridged"):
			if !passed {
				t.Errorf("unabridged should pass: %+v", r.Verdict)
			}
			bestAudioID = r.ID
		case strings.Contains(r.Name, "Abridged"), strings.Contains(r.Name, "Dramatized"), strings.Contains(r.Name, "Hollis Grane"):
			if passed {
				t.Errorf("%q should be refused: %+v", r.Name, r.Verdict)
			}
		case strings.Contains(r.Name, "Mara Ellwood - The Salt Lantern (2015) [EPUB]"):
			if !passed {
				t.Errorf("good epub should pass: %+v", r.Verdict)
			}
		}
	}

	// Choosing a passing book Release now picks it and notifies OnChosen.
	ch, err := s.Choose(context.Background(), bestAudioID, audioSlot, false, domain.System)
	if err != nil {
		t.Fatalf("Choose book release: %v", err)
	}
	if ch.ReleaseID != bestAudioID || ch.SlotID != audioSlot {
		t.Fatalf("Choose got %+v, want rel=%d slot=%d", ch, bestAudioID, audioSlot)
	}
	if chosenSlot != audioSlot || chosenRel != bestAudioID {
		t.Fatalf("OnChosen got slot=%d rel=%d, want %d %d", chosenSlot, chosenRel, audioSlot, bestAudioID)
	}

	// Turning down a book Release works.
	if err := s.TurnDownFor(context.Background(), bestAudioID, audioSlot, "want another copy", domain.System); err != nil {
		t.Fatalf("TurnDownFor book release: %v", err)
	}
}

func TestSourceSwitchOffPreservesBookSettings(t *testing.T) {
	ctx := context.Background()
	fx := seed(t, "http://127.0.0.1:9999")
	st := fx.s

	// With books switch ON, enable book kind and ebook/audiobook categories on the Source.
	t.Setenv("HOLYARRS_FLAGS", "books")
	cats := map[string][]int{"movie": {2000}, "ebook": {7020}, "audiobook": {3030}}
	src, err := Change(ctx, st, nil, fx.srcID, Input{
		Name:       "Books Source",
		Format:     "torznab",
		URL:        "http://127.0.0.1:9999",
		Kinds:      []string{"movie", "book"},
		Categories: cats,
		AllowLocal: boolPtr(true),
	}, domain.System)
	if err != nil {
		t.Fatalf("save with books on: %v", err)
	}
	if !slices.Contains(src.Kinds, "book") || len(src.Categories["ebook"]) != 1 || len(src.Categories["audiobook"]) != 1 {
		t.Fatalf("expected book kind & categories saved: %+v", src)
	}

	// With books switch OFF, the UI form submits kinds/categories without book fields.
	t.Setenv("HOLYARRS_FLAGS", "")
	offCats := map[string][]int{"movie": {2000, 2040}}
	if _, err := Change(ctx, st, nil, fx.srcID, Input{
		Name:       "Books Source Renamed",
		Format:     "torznab",
		URL:        "http://127.0.0.1:9999",
		Kinds:      []string{"movie"},
		Categories: offCats,
		AllowLocal: boolPtr(true),
	}, domain.System); err != nil {
		t.Fatalf("save with books off: %v", err)
	}

	// Turn books switch back ON: book kind and ebook/audiobook categories must survive!
	t.Setenv("HOLYARRS_FLAGS", "books")
	var after domain.Source
	if err := database.Get(ctx, st.Read(), "sources", fx.srcID, &after); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(after.Kinds, "book") {
		t.Errorf("saving Source with books off dropped book kind: kinds=%v", after.Kinds)
	}
	if len(after.Categories["ebook"]) != 1 || after.Categories["ebook"][0] != 7020 {
		t.Errorf("saving Source with books off dropped ebook categories: %+v", after.Categories)
	}
	if len(after.Categories["audiobook"]) != 1 || after.Categories["audiobook"][0] != 3030 {
		t.Errorf("saving Source with books off dropped audiobook categories: %+v", after.Categories)
	}
	if len(after.Categories["movie"]) != 2 {
		t.Errorf("movie category update was not saved: %+v", after.Categories)
	}
}

func boolPtr(b bool) *bool { return &b }
