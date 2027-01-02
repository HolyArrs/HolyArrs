package sources

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestBookSearchValuesAndCategories(t *testing.T) {
	capsAll := Caps{
		Search: true, BookSearch: true,
		Params:     map[string][]string{"search": {"q"}, "book": {"q", "author", "title", "isbn"}},
		Categories: []int{2000, 3000, 3030, 5000, 7000, 7020},
	}
	// With ISBN supported and withIDs true: asks by ISBN.
	v, ids, err := searchValues(Query{Book: true, Author: "Mara Ellwood", Title: "The Salt Lantern", ISBN: "9780001100015"}, capsAll, true)
	if err != nil || !ids || v.Get("t") != "book" || v.Get("isbn") != "9780001100015" {
		t.Fatalf("isbn query = %v ids=%v err=%v", v, ids, err)
	}
	// Without ISBN support (like the stand-in): asks t=book with author and title.
	capsNoISBN := Caps{
		Search: true, BookSearch: true,
		Params: map[string][]string{"search": {"q"}, "book": {"q", "author", "title"}},
	}
	v, ids, err = searchValues(Query{Book: true, Author: "Mara Ellwood", Title: "The Salt Lantern", ISBN: "9780001100015"}, capsNoISBN, true)
	if err != nil || ids || v.Get("t") != "book" || v.Get("author") != "Mara Ellwood" || v.Get("title") != "The Salt Lantern" {
		t.Fatalf("author+title query = %v ids=%v err=%v", v, ids, err)
	}
	// Fallback to t=search when book-search is not supported.
	capsWords := Caps{Search: true, Params: map[string][]string{"search": {"q"}}}
	v, ids, err = searchValues(Query{Book: true, Author: "Mara Ellwood", Title: "The Salt Lantern"}, capsWords, true)
	if err != nil || ids || v.Get("t") != "search" || v.Get("q") != "Mara Ellwood The Salt Lantern" {
		t.Fatalf("fallback query = %v ids=%v err=%v", v, ids, err)
	}
	// Book categories stay strictly 7020 (ebook) and 3030 (audiobook), never movie or music.
	src := domain.Source{Categories: map[string][]int{"movie": {2000}, "tv": {5000}, "music": {3000}}}
	if got := bookCategories(src, mediafiles.BookEbook); !slices.Equal(got, []int{7020}) {
		t.Fatalf("ebook cats = %v, want [7020]", got)
	}
	if got := bookCategories(src, mediafiles.BookAudiobook); !slices.Equal(got, []int{3030}) {
		t.Fatalf("audiobook cats = %v, want [3030]", got)
	}
	custom := domain.Source{Categories: map[string][]int{"ebook": {7020, 7000}, "audiobook": {3030}}}
	if got := bookCategories(custom, mediafiles.BookEbook); !slices.Equal(got, []int{7020, 7000}) {
		t.Fatalf("custom ebook cats = %v", got)
	}
}

func TestBookClientCapsAndSearch(t *testing.T) {
	var seen []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Query())
		if r.URL.Query().Get("t") == "caps" {
			w.Write([]byte(`<?xml version="1.0"?><caps><limits max="50"/><searching><search available="yes" supportedParams="q"/><book-search available="yes" supportedParams="q,author,title"/></searching><categories><category id="3000"><subcat id="3030"/></category><category id="7000"><subcat id="7020"/></category></categories></caps>`))
			return
		}
		w.Write([]byte(`<?xml version="1.0"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><item><title>Mara Ellwood - The Salt Lantern (2015) [EPUB]</title><guid>g1</guid><enclosure url="http://127.0.0.1/a.torrent" length="2100000" type="application/x-bittorrent"/><torznab:attr name="seeders" value="24"/></item></channel></rss>`))
	}))
	defer srv.Close()

	cl := New(Config{URL: srv.URL, APIKey: "k", Format: "torznab", Protocol: "torrent", AllowLocal: true})
	caps, err := cl.Caps(context.Background())
	if err != nil || !caps.BookSearch || !caps.Supports("book", "author") || !caps.Supports("book", "title") {
		t.Fatalf("caps = %+v err=%v", caps, err)
	}
	items, err := cl.Search(context.Background(), Query{Book: true, BookFormat: mediafiles.BookEbook, Author: "Mara Ellwood", Title: "The Salt Lantern", Categories: []int{7020}})
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v err=%v", items, err)
	}
	last := seen[len(seen)-1]
	if last.Get("t") != "book" || last.Get("cat") != "7020" || last.Get("author") != "Mara Ellwood" || last.Get("title") != "The Salt Lantern" {
		t.Fatalf("sent params = %v", last)
	}
}

func TestBookSourceKindsHiddenWhenOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	var src domain.Source
	if _, _, err := fill(Input{Name: "BookSite", Format: "torznab", URL: "http://127.0.0.1/api", APIKey: "k", AllowLocal: ptr(true)}, &src, true); err != nil {
		t.Fatalf("fill on: %v", err)
	}
	if !slices.Contains(src.Kinds, "book") || !slices.Equal(src.Categories["ebook"], []int{7020}) || !slices.Equal(src.Categories["audiobook"], []int{3030}) {
		t.Fatalf("new source with books on: kinds=%v cats=%v", src.Kinds, src.Categories)
	}

	// Switch off: SourceView hides book kind and book categories, and saving "book" is refused.
	t.Setenv("HOLYARRS_FLAGS", "")
	v := SourceViewOf(src, Summary{})
	if slices.Contains(v.Kinds, "book") || len(v.Categories["ebook"]) > 0 || len(v.Categories["audiobook"]) > 0 {
		t.Fatalf("SourceView leaked books while off: kinds=%v cats=%v", v.Kinds, v.Categories)
	}
	var bad domain.Source
	if _, _, err := fill(Input{Name: "BookSite2", Format: "torznab", URL: "http://127.0.0.1/api", APIKey: "k", Kinds: []string{"book"}}, &bad, true); err == nil {
		t.Fatalf("expected error adding book kind while switch is off")
	}
}

func TestBookReleaseRemainsHiddenAfterChangeMatch(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	f := seed(t, "http://127.0.0.1/api")
	ctx := context.Background()

	// Insert a book Title, Item, Version, Slot, and a Release matched to that Slot.
	var slotID, relID int64
	err := f.s.Write(ctx, func(tx *sql.Tx) error {
		now := database.FormatTime(time.Now().UTC())
		res, err := tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, why_added)
			VALUES (?, 'system', ?, 'system', 'book', 'The Salt Lantern', 'salt lantern', 'holyarrs', 'by_hand')`, now, now)
		if err != nil {
			return err
		}
		tid, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, kind) VALUES (?, 'system', ?, 'system', ?, 'book')`, now, now, tid)
		if err != nil {
			return err
		}
		iid, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, book_format)
			VALUES (?, 'system', ?, 'system', ?, 'Ebook', (SELECT id FROM pick_rules LIMIT 1), (SELECT id FROM library_folders LIMIT 1), 'Mara/Salt', 1, 'ebook')`, now, now, tid)
		if err != nil {
			return err
		}
		vid, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state) VALUES (?, 'system', ?, 'system', ?, ?, 'wanted')`, now, now, iid, vid)
		if err != nil {
			return err
		}
		slotID, _ = res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO releases (created_at, created_by, updated_at, updated_by, source_id, name, link_ref, protocol, matched_slot_ids, verdict, found_by, state)
			VALUES (?, 'system', ?, 'system', ?, 'Mara Ellwood - The Salt Lantern [EPUB]', 'http://127.0.0.1/a.torrent', 'torrent', json(?), '{}', 'hand_search', 'held')`,
			now, now, f.srcID, jsonText([]int64{slotID}))
		if err != nil {
			return err
		}
		relID, _ = res.LastInsertId()
		// Simulate Change match: ForgetSlotsTx clears matched_slot_ids to '[]'.
		return ForgetSlotsTx(ctx, tx, []int64{slotID})
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify matched_slot_ids is now empty, yet the Release is STILL known as a book's while the switch is off.
	var slotsJSON string
	if err := f.s.Read().QueryRowContext(ctx, "SELECT matched_slot_ids FROM releases WHERE id = ?", relID).Scan(&slotsJSON); err != nil {
		t.Fatal(err)
	}
	if slotsJSON != "[]" {
		t.Fatalf("matched_slot_ids = %s, want []", slotsJSON)
	}

	t.Setenv("HOLYARRS_FLAGS", "")
	var isBook bool
	if err := f.s.Read().QueryRowContext(ctx, ReleaseOfBookSQL, relID).Scan(&isBook); err != nil {
		t.Fatal(err)
	}
	if !isBook {
		t.Fatalf("book Release with empty matched_slot_ids was forgotten after Change match")
	}
	var shown int
	if err := f.s.Read().QueryRowContext(ctx, "SELECT count(*) FROM releases WHERE id = ? AND "+shownReleaseSQL("releases"), relID).Scan(&shown); err != nil {
		t.Fatal(err)
	}
	if shown != 0 {
		t.Fatalf("book Release with empty matched_slot_ids leaked through shownReleaseSQL while switch is off")
	}
}
