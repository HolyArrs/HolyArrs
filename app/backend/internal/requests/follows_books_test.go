package requests

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

type followBookStub struct {
	books   map[string]metadata.Book
	authors map[string]metadata.BookAuthor
	series  map[string]metadata.BookSeries
}

func (s *followBookStub) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	b, ok := s.books[id]
	if !ok {
		return metadata.Book{}, metadata.ErrNotFound
	}
	return b, nil
}
func (s *followBookStub) BookBy(context.Context, string, string, string) (metadata.Book, error) {
	return metadata.Book{}, metadata.ErrNotFound
}
func (s *followBookStub) Search(context.Context, metadata.BookQuery) (metadata.BookPage, error) {
	return metadata.BookPage{}, nil
}
func (s *followBookStub) Cover(metadata.Book) string        { return "" }
func (s *followBookStub) Photo(metadata.BookAuthor) string  { return "" }
func (s *followBookStub) Author(_ context.Context, id string, _ int) (metadata.BookAuthor, error) {
	a, ok := s.authors[id]
	if !ok {
		return metadata.BookAuthor{}, metadata.ErrNotFound
	}
	return a, nil
}
func (s *followBookStub) Series(_ context.Context, id string) (metadata.BookSeries, error) {
	sr, ok := s.series[id]
	if !ok {
		return metadata.BookSeries{}, metadata.ErrNotFound
	}
	return sr, nil
}

func TestBookFollowsAutoAddMemberIsolationAndGateOpens(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "db.sqlite"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	q := jobs.New(st, jobs.Options{})

	booksDir := filepath.Join(t.TempDir(), "books")
	if err := os.MkdirAll(booksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var ownerID, memberID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if ownerID, err = database.Insert(tx, "users", &domain.User{Name: "Owner", Role: "owner", State: "active"}, domain.System); err != nil {
			return err
		}
		if memberID, err = database.Insert(tx, "users", &domain.User{Name: "Sam", Role: "member", State: "active"}, domain.System); err != nil {
			return err
		}
		f := &mediafiles.LibraryFolder{Kind: "book", Path: booksDir, Label: "Books", Health: "ok", SameDiskAs: []int64{}}
		if _, err := database.Insert(tx, "library_folders", f, domain.System); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2027, 5, 1, 12, 0, 0, 0, time.UTC)
	ebookFuture := now.AddDate(0, 0, 20).Format("2006-01-02")
	audioFuture := now.AddDate(0, 0, 50).Format("2006-01-02")
	stub := &followBookStub{
		books: map[string]metadata.Book{
			"bk-glass": {
				ID:             "bk-glass",
				Title:          "The Glass Harbour",
				FirstPublished: ebookFuture,
				Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
				Series:         []metadata.BookPlace{{ID: "se-tide", Name: "Tidewater Lamps", Position: "3", Main: true}},
				Editions: []metadata.BookEdition{
					{ID: "ed-ebook", Format: "ebook", Published: ebookFuture},
					{ID: "ed-audio", Format: "audiobook", Published: audioFuture},
				},
			},
			"bk-never": {
				ID:             "bk-never",
				Title:          "The Forgotten Pier",
				FirstPublished: "2020-01-01",
				Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
				Editions:       []metadata.BookEdition{{ID: "ed-never-eb", Format: "ebook", Published: "2020-01-01"}},
			},
			"bk-removed": {
				ID:             "bk-removed",
				Title:          "The Broken Mooring",
				FirstPublished: "2021-01-01",
				Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
				Editions:       []metadata.BookEdition{{ID: "ed-rem-eb", Format: "ebook", Published: "2021-01-01"}},
			},
			"bk-adult": {
				ID:             "bk-adult",
				Title:          "The Velvet Tide",
				FirstPublished: "2021-01-01",
				Adult:          true,
				Authors:        []metadata.BookAuthorName{{ID: "au-mara", Name: "Mara Ellwood"}},
			},
		},
		authors: map[string]metadata.BookAuthor{
			"au-mara": {
				ID:   "au-mara",
				Name: "Mara Ellwood",
				Books: []metadata.BookRow{
					{ID: "bk-glass", Title: "The Glass Harbour", HasEbook: true, HasAudiobook: true},
					{ID: "bk-never", Title: "The Forgotten Pier", HasEbook: true},
					{ID: "bk-removed", Title: "The Broken Mooring", HasEbook: true},
				},
			},
		},
		series: map[string]metadata.BookSeries{
			"se-tide": {
				ID:   "se-tide",
				Name: "Tidewater Lamps",
				Books: []metadata.BookRow{
					{ID: "bk-glass", Title: "The Glass Harbour", HasEbook: true, HasAudiobook: true},
				},
			},
		},
	}

	curTime := now
	lib := &library.Service{Store: st, Queue: q, Books: stub, Now: func() time.Time { return curTime }}
	svc := &Service{Store: st, Library: lib, Now: func() time.Time { return curTime }}
	lib.OnBookGateOpened = svc.TellBookGateOpened
	lib.SyncBookFollows = svc.SyncBookFollows

	// Seed bk-never on never_add and bk-removed as removed in titles.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		na := mediafiles.NeverAdd{Kind: "book", SourceIDs: map[string]string{"holyarrs": "bk-never"}, Name: "The Forgotten Pier", Reason: "deleted"}
		_, err := database.Insert(tx, "never_add", &na, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	remTitle, _, err := lib.AddBook(ctx, "holyarrs:bk-removed", library.BookAddOptions{Forms: []library.BookForm{{Format: "ebook"}}}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET state = 'removed' WHERE id = ?", remTitle)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	owner := Person{UserID: ownerID, Name: "Owner", Owner: true, ManageLibrary: true}
	member := Person{UserID: memberID, Name: "Sam"}
	kid := Person{UserID: memberID, Name: "Kid", MaxRating: "PG"}
	noBooks := Person{UserID: memberID, Name: "NoBooks", Hidden: []string{"books"}}

	// Hidden Books user and Kid adult book checks.
	if _, err := svc.FollowBookSet(ctx, noBooks, "series", "holyarrs:se-tide", BookSetFollowInput{}); !errors.Is(err, ErrAboveLimit) {
		t.Fatalf("expected ErrAboveLimit for hidden books user, got %v", err)
	}
	if _, err := svc.FollowBookID(ctx, kid, "bk-adult"); !errors.Is(err, ErrAboveLimit) {
		t.Fatalf("expected ErrAboveLimit for kid following adult book, got %v", err)
	}

	// Walk F1 part 1: Member follows the series (even trying auto_add=true) -> NEVER auto-adds anything!
	wantAuto := true
	mf, err := svc.FollowBookSet(ctx, member, "series", "holyarrs:se-tide", BookSetFollowInput{Formats: []string{"ebook"}, AutoAdd: &wantAuto})
	if err != nil {
		t.Fatalf("member FollowBookSet: %v", err)
	}
	if !mf.Following || mf.AutoAdd {
		t.Fatalf("member follow should be following=true, auto_add=false; got %+v", mf)
	}
	var bookCount int
	if err := st.Read().QueryRow(`SELECT count(*) FROM titles WHERE kind = 'book' AND state != 'removed'`).Scan(&bookCount); err != nil {
		t.Fatal(err)
	}
	if bookCount != 0 {
		t.Fatalf("member follow must not add any books, found %d", bookCount)
	}

	// Walk F1 part 2: Owner follows Mara Ellwood choosing both forms -> adds The Glass Harbour ONCE with author_follow;
	// bk-never (Never-add) and bk-removed (removed) stay away!
	of, err := svc.FollowBookSet(ctx, owner, "author", "holyarrs:au-mara", BookSetFollowInput{Formats: []string{"ebook", "audiobook"}})
	if err != nil {
		t.Fatalf("owner FollowBookSet: %v", err)
	}
	if !of.Following || !of.AutoAdd {
		t.Fatalf("owner follow should be following=true, auto_add=true; got %+v", of)
	}
	ts, err := database.Select[mediafiles.Title](ctx, st.Read(), "titles", "kind = 'book' AND state != 'removed'")
	if err != nil || len(ts) != 1 {
		t.Fatalf("expected 1 active book added (The Glass Harbour), got %d err=%v", len(ts), err)
	}
	glass := ts[0]
	if glass.Name != "The Glass Harbour" || glass.WhyAdded != "author_follow" {
		t.Fatalf("got book %q why_added=%q, want The Glass Harbour / author_follow", glass.Name, glass.WhyAdded)
	}
	// A second sync pass adds nothing.
	if n, err := svc.SyncBookFollows(ctx); err != nil || n != 0 {
		t.Fatalf("second SyncBookFollows added %d (err=%v), want 0", n, err)
	}

	// Check both versions exist and both slots are currently not_out_yet.
	vs, err := database.Select[mediafiles.Version](ctx, st.Read(), "versions", "title_id = ? ORDER BY id", glass.ID)
	if err != nil || len(vs) != 2 {
		t.Fatalf("expected 2 versions (ebook + audiobook), got %d err=%v", len(vs), err)
	}
	var ebookSlotID, audioSlotID int64
	for _, v := range vs {
		sls, err := database.Select[mediafiles.Slot](ctx, st.Read(), "slots", "version_id = ?", v.ID)
		if err != nil || len(sls) != 1 {
			t.Fatalf("slots for version %d: %v err=%v", v.ID, sls, err)
		}
		sl := sls[0]
		if sl.State != mediafiles.SlotNotOutYet {
			t.Fatalf("expected %s slot to start not_out_yet, got %s", v.BookFormat, sl.State)
		}
		if v.BookFormat == mediafiles.BookEbook {
			ebookSlotID = sl.ID
		} else {
			audioSlotID = sl.ID
		}
	}

	// Walk F3: Move ebook release date to today while audiobook stays ahead; refresh book!
	todayStr := curTime.Format("2006-01-02")
	b := stub.books["bk-glass"]
	b.FirstPublished = todayStr
	b.Editions[0].Published = todayStr
	stub.books["bk-glass"] = b

	out, err := lib.RefreshTitle(ctx, glass.ID, domain.System, nil)
	if err != nil {
		t.Fatalf("RefreshTitle: %v", err)
	}
	if len(out.Opened) != 1 || out.Opened[0] != ebookSlotID {
		t.Fatalf("expected only ebook slot %d to open, got %v", ebookSlotID, out.Opened)
	}

	// Verify audiobook slot is STILL not_out_yet, ebook is wanted.
	var ebState, auState string
	_ = st.Read().QueryRow(`SELECT state FROM slots WHERE id = ?`, ebookSlotID).Scan(&ebState)
	_ = st.Read().QueryRow(`SELECT state FROM slots WHERE id = ?`, audioSlotID).Scan(&auState)
	if ebState != string(mediafiles.SlotWanted) || auState != string(mediafiles.SlotNotOutYet) {
		t.Fatalf("slot states: ebook=%s audiobook=%s, want wanted / not_out_yet", ebState, auState)
	}

	// Verify ONLY ebookSlotID has a queued search_slot job (NEVER audioSlotID!).
	js, err := database.Select[domain.Job](ctx, st.Read(), "jobs", "kind = ?", library.KindSearchSlot)
	if err != nil {
		t.Fatal(err)
	}
	if len(js) != 1 || js[0].Subject == nil || js[0].Subject.ID != ebookSlotID {
		t.Fatalf("expected exactly 1 search_slot job for ebook slot %d, got %+v", ebookSlotID, js)
	}

	// Verify both member (series follower) and owner (author follower) got told ONCE.
	var memberMsgs, ownerMsgs int
	_ = st.Read().QueryRow(`SELECT count(*) FROM messages WHERE user_id = ? AND title_id = ?`, memberID, glass.ID).Scan(&memberMsgs)
	_ = st.Read().QueryRow(`SELECT count(*) FROM messages WHERE user_id = ? AND title_id = ?`, ownerID, glass.ID).Scan(&ownerMsgs)
	if memberMsgs != 1 || ownerMsgs != 1 {
		t.Fatalf("expected 1 notice each for member and owner, got member=%d owner=%d", memberMsgs, ownerMsgs)
	}

	// Calling TellBookGateOpened again does NOT notify a second time.
	svc.TellBookGateOpened(ctx, glass.ID, mediafiles.BookEbook)
	_ = st.Read().QueryRow(`SELECT count(*) FROM messages WHERE user_id = ? AND title_id = ?`, memberID, glass.ID).Scan(&memberMsgs)
	if memberMsgs != 1 {
		t.Fatalf("expected member still to have 1 notice after repeat call, got %d", memberMsgs)
	}

	// Following lists member's series follow when books is on, and hides it when books is off.
	fs, err := svc.Following(ctx, memberID)
	if err != nil || len(fs) != 1 || fs[0].Kind != "book_series" {
		t.Fatalf("member Following with books on: got %+v err=%v", fs, err)
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	fsOff, err := svc.Following(ctx, memberID)
	if err != nil || len(fsOff) != 0 {
		t.Fatalf("member Following with books off must be empty, got %+v err=%v", fsOff, err)
	}
}

func TestBookFollowsReviewFixes(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "db.sqlite"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	q := jobs.New(st, jobs.Options{})
	booksDir := filepath.Join(t.TempDir(), "books")
	if err := os.MkdirAll(booksDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var mgrID, kidID, hiddenID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if mgrID, err = database.Insert(tx, "users", &domain.User{Name: "Mgr", Role: "member", State: "active", Perms: `["manage_library"]`}, domain.System); err != nil {
			return err
		}
		if kidID, err = database.Insert(tx, "users", &domain.User{Name: "Kid", Role: "member", State: "active"}, domain.System); err != nil {
			return err
		}
		if _, err = tx.Exec(`UPDATE users SET max_rating = 'PG' WHERE id = ?`, kidID); err != nil {
			return err
		}
		if hiddenID, err = database.Insert(tx, "users", &domain.User{Name: "NoBooks", Role: "member", State: "active"}, domain.System); err != nil {
			return err
		}
		if _, err = tx.Exec(`UPDATE users SET hidden_parts = '["books"]' WHERE id = ?`, hiddenID); err != nil {
			return err
		}
		lf := &mediafiles.LibraryFolder{Kind: "book", Path: booksDir, Label: "Books", Health: "ok", SameDiskAs: []int64{}}
		_, err = database.Insert(tx, "library_folders", lf, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	today := time.Date(2027, 6, 1, 12, 0, 0, 0, time.UTC)
	future := today.AddDate(0, 0, 15).Format("2006-01-02")
	stub := &followBookStub{
		books: map[string]metadata.Book{
			"bk-ebook-only": {
				ID: "bk-ebook-only", Title: "Ebook Only Tale", FirstPublished: "2020-01-01",
				Authors:  []metadata.BookAuthorName{{ID: "au-one", Name: "Author One"}},
				Editions: []metadata.BookEdition{{ID: "ed-eb", Format: "ebook", Published: "2020-01-01"}},
			},
			"bk-new": {
				ID: "bk-new", Title: "Second Tale", FirstPublished: "2024-01-01",
				Authors:  []metadata.BookAuthorName{{ID: "au-one", Name: "Author One"}},
				Editions: []metadata.BookEdition{{ID: "ed-new-au", Format: "audiobook", Published: "2024-01-01"}},
			},
			"bk-adult-future": {
				ID: "bk-adult-future", Title: "Adult Future Tale", FirstPublished: future, Adult: true,
				Authors:  []metadata.BookAuthorName{{ID: "au-one", Name: "Author One"}},
				Editions: []metadata.BookEdition{{ID: "ed-ad-eb", Format: "ebook", Published: future}},
			},
		},
		authors: map[string]metadata.BookAuthor{
			"au-one": {
				ID: "au-one", Name: "Author One",
				Books: []metadata.BookRow{
					{ID: "bk-ebook-only", Title: "Ebook Only Tale", HasEbook: true, HasAudiobook: false},
				},
			},
		},
	}
	lib := &library.Service{Store: st, Queue: q, Books: stub, Now: func() time.Time { return today }}
	svc := &Service{Store: st, Library: lib, Now: func() time.Time { return today }}
	lib.OnBookGateOpened = svc.TellBookGateOpened

	// Finding 3: Audiobook-only follow skips an ebook-only book instead of adding a phantom audiobook.
	mgr := Person{UserID: mgrID, Name: "Mgr", ManageLibrary: true}
	if _, err := svc.FollowBookSet(ctx, mgr, "author", "holyarrs:au-one", BookSetFollowInput{Formats: []string{"audiobook"}}); err != nil {
		t.Fatalf("FollowBookSet: %v", err)
	}
	var added int
	_ = st.Read().QueryRow(`SELECT count(*) FROM titles WHERE kind = 'book'`).Scan(&added)
	if added != 0 {
		t.Fatalf("audiobook-only follow must skip ebook-only book, added %d", added)
	}

	// Finding 2: Revoking manage_library stops SyncBookFollows from adding new books on their behalf.
	stub.authors["au-one"] = metadata.BookAuthor{
		ID: "au-one", Name: "Author One",
		Books: []metadata.BookRow{{ID: "bk-new", Title: "Second Tale", HasAudiobook: true}},
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET perms = '[]' WHERE id = ?`, mgrID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.SyncBookFollows(ctx); err != nil || n != 0 {
		t.Fatalf("revoked manager follow must not auto-add, added=%d err=%v", n, err)
	}

	// Finding 1: Kid following Author One and user with hidden_parts=["books"] must NOT get release-day notice for an adult book.
	if _, err := svc.FollowBookSet(ctx, Person{UserID: kidID, Name: "Kid", MaxRating: "PG"}, "author", "holyarrs:au-one", BookSetFollowInput{}); err != nil {
		t.Fatal(err)
	}
	// Seed hidden user's follow from before books was hidden.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(upsertBookSetFollowSQL, hiddenID, "author", "au-one", "Author One", 0, `["ebook"]`, 0, 0, 0, database.FormatTime(today))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	adultTitleID, _, err := lib.AddBook(ctx, "holyarrs:bk-adult-future", library.BookAddOptions{Forms: []library.BookForm{{Format: "ebook"}}}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	svc.TellBookGateOpened(ctx, adultTitleID, mediafiles.BookEbook)
	var kidMsgs, hiddenMsgs int
	_ = st.Read().QueryRow(`SELECT count(*) FROM messages WHERE user_id = ?`, kidID).Scan(&kidMsgs)
	_ = st.Read().QueryRow(`SELECT count(*) FROM messages WHERE user_id = ?`, hiddenID).Scan(&hiddenMsgs)
	if kidMsgs != 0 || hiddenMsgs != 0 {
		t.Fatalf("adult release notice leaked: kidMsgs=%d hiddenMsgs=%d, want 0/0", kidMsgs, hiddenMsgs)
	}

	// Finding 8: Unfollowing after metadata merges au-one -> au-merged removes the old au-one row too.
	stub.authors["au-one"] = metadata.BookAuthor{ID: "au-merged", Name: "Author One"}
	if err := svc.UnfollowBookSet(ctx, kidID, "author", "holyarrs:au-one"); err != nil {
		t.Fatalf("UnfollowBookSet after merge: %v", err)
	}
	var left int
	_ = st.Read().QueryRow(`SELECT count(*) FROM book_set_follows WHERE user_id = ? AND source_id = 'au-one'`, kidID).Scan(&left)
	if left != 0 {
		t.Fatalf("expected merged author follow row deleted, found %d", left)
	}
}
