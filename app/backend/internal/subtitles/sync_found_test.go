package subtitles

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/sites/fakesite"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/subtext"
)

// A subtitle another app left beside the video, such as Bazarr's, is synced
// only while the owner allows it. It stays that app's file afterwards, and an
// undo gives back its exact bytes, also once the setting is off again.
func TestService_SyncFound(t *testing.T) {
	f := newFix(t)
	s, q := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	fc, err := s.load(ctx, f.movieFile)
	if err != nil {
		t.Fatal(err)
	}
	rel := SubtitleName(fc.file.RelativePath, "en", false, false, "hi", "srt")
	// Windows line ends and an old encoding: a fix writes neither back.
	bazarr := "1\r\n00:00:01,000 --> 00:00:02,000\r\nCaf\xe9\r\n\r\n"
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(f.abs(rel), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(f.abs(rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	allow := func(on bool) {
		t.Helper()
		set := ReadSettings(ctx, f.st.Read())
		set.SyncFound = on
		if err := SaveSettings(ctx, f.st, set, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	// now1 looks at the folder again and returns the file's one row.
	now1 := func() Subtitle {
		t.Helper()
		if _, err := s.Look(ctx, f.movieFile, domain.System); err != nil {
			t.Fatal(err)
		}
		rows, err := database.Select[Subtitle](ctx, f.st.Read(), "subtitles", "place = 'beside' AND state = 'present'")
		if err != nil || len(rows) != 1 || rows[0].Origin != "found" {
			t.Fatalf("%v %+v", err, rows)
		}
		return rows[0]
	}
	write(bazarr)
	first := now1()
	fix := subtext.Fix{OffsetMS: 2000}
	if _, err := s.Sync(ctx, first.ID, fix, domain.System); err != ErrNotOurs || read() != bazarr {
		t.Fatalf("off: %v", err)
	}

	allow(true)
	synced, err := s.Sync(ctx, first.ID, fix, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	moved := read()
	if !strings.Contains(moved, "00:00:03,000 --> 00:00:04,000") || heldWith(t, f, "Caf\xe9") != 1 {
		t.Fatalf("%q", moved)
	}
	// The next look keeps the row, and nothing takes it for HolyArrs's own.
	if again := now1(); again.ID != synced.ID || again.Sync["original"] == nil {
		t.Fatalf("%+v", again)
	}
	if _, err := s.CleanAgain(ctx, synced.ID, domain.System); err != ErrNotOurs {
		t.Fatalf("clean: %v", err)
	}
	if err := s.TurnDown(ctx, synced.ID, "wrong film", domain.System); err == nil || read() != moved {
		t.Fatalf("turn down: %v", err)
	}
	*q = nil
	wishAll(t, f, Want{Language: "en"})
	for _, by := range []SearchOptions{{}, {Better: true}} {
		if _, err := s.Search(ctx, f.movieFile, by, domain.System); err != nil || read() != moved {
			t.Fatalf("a search changed it: %v", err)
		}
	}

	// A clean the owner asked for is no reason to refuse the undo.
	set := ReadSettings(ctx, f.st.Read())
	set.Clean = map[string]subtext.Tidy{EveryLanguage: {Caps: true, Spacing: true, Ads: true}}
	if err := SaveSettings(ctx, f.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CleanOne(ctx, synced.ID, true, domain.System); err != nil {
		t.Fatal(err)
	}
	allow(false)
	back, err := s.UndoSync(ctx, now1().ID, domain.System)
	if err != nil || back.Origin != "found" || read() != bazarr {
		t.Fatalf("undo: %v %+v %q", err, back, read())
	}
	if _, err := s.Sync(ctx, now1().ID, fix, domain.System); err != ErrNotOurs {
		t.Fatalf("off again: %v", err)
	}

	// The other app replaced the file after the fix: its new file stays.
	allow(true)
	if synced, err = s.Sync(ctx, now1().ID, fix, domain.System); err != nil {
		t.Fatal(err)
	}
	newer := "1\n00:00:05,000 --> 00:00:06,000\nA better one\n\n"
	write(newer)
	if _, err := s.UndoSync(ctx, synced.ID, domain.System); !errors.Is(err, ErrNoUndo) || read() != newer {
		t.Fatalf("undo over a newer file: %v", err)
	}
	// Cleaning that new file does not turn it into the synced one.
	write("1\n00:00:05,000 --> 00:00:06,000\nA BETTER ONE , TOO\n\n")
	if cleaned, err := s.CleanOne(ctx, synced.ID, true, domain.System); err != nil || !cleaned {
		t.Fatalf("clean the newer file: %v %v", cleaned, err)
	}
	newer = read()
	if _, err := s.UndoSync(ctx, now1().ID, domain.System); !errors.Is(err, ErrNoUndo) || read() != newer {
		t.Fatalf("undo over a cleaned newer file: %v", err)
	}
}

// The originals of two fixes on another app's subtitle go once the holding
// days are over. The synced file stays, and there is nothing left to undo.
func TestService_SyncFoundHoldingDays(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	fc, err := s.load(ctx, f.movieFile)
	if err != nil {
		t.Fatal(err)
	}
	rel := strings.TrimSuffix(SubtitleName(fc.file.RelativePath, "en", false, false, "hi", "srt"), "srt") + "SRT"
	if err := os.WriteFile(f.abs(rel), []byte("1\n00:00:01,000 --> 00:00:02,000\nHello there\n\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Look(ctx, f.movieFile, domain.System); err != nil {
		t.Fatal(err)
	}
	set := ReadSettings(ctx, f.st.Read())
	set.SyncFound = true
	if err := SaveSettings(ctx, f.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
	sync := func(daysAgo int) Subtitle {
		t.Helper()
		now = func() time.Time { return time.Now().UTC().AddDate(0, 0, -daysAgo) }
		t.Cleanup(func() { now = func() time.Time { return time.Now().UTC() } })
		row, err := s.Sync(ctx, presentRow(t, f).ID, subtext.Fix{OffsetMS: 1000}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	sync(21)
	last := sync(20)
	lib := &library.Service{Store: f.st}
	if heldWith(t, f, "Hello there") != 2 {
		t.Fatal("the originals of both fixes are not held")
	}
	if n, err := lib.CleanHolding(ctx, domain.System); err != nil || n != 2 || heldWith(t, f, "Hello there") != 0 {
		t.Fatalf("holding folder: %d %v", n, err)
	}
	if text := readText(t, f.abs(rel)); !strings.Contains(text, "00:00:03,000 --> 00:00:04,000") {
		t.Fatalf("the synced file: %q", text)
	}
	if _, err := s.UndoSync(ctx, last.ID, domain.System); !errors.Is(err, ErrNoUndo) {
		t.Fatalf("undo without an original: %v", err)
	}
}

// foundMovieSub puts another app's English subtitle beside the movie, looks at
// the folder and allows Sync fix on it. It returns the file's full path.
func foundMovieSub(t *testing.T, f *fix, s *Service) string {
	t.Helper()
	ctx := context.Background()
	fc, err := s.load(ctx, f.movieFile)
	if err != nil {
		t.Fatal(err)
	}
	full := f.abs(SubtitleName(fc.file.RelativePath, "en", false, false, "hi", "srt"))
	if err := os.WriteFile(full, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello there\n\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	set := ReadSettings(ctx, f.st.Read())
	set.SyncFound = true
	if err := SaveSettings(ctx, f.st, set, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Look(ctx, f.movieFile, domain.System); err != nil {
		t.Fatal(err)
	}
	return full
}

// Once the other app has put a new file in the synced one's place, the row
// says so: the fix is over, and the new file can be synced and undone itself.
// A file that can't be read for now is no new file.
func TestService_SyncFoundReplacedByItsApp(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	full := foundMovieSub(t, f, s)
	look := func() Subtitle {
		t.Helper()
		if _, err := s.Look(ctx, f.movieFile, domain.System); err != nil {
			t.Fatal(err)
		}
		return presentRow(t, f)
	}
	fix := subtext.Fix{OffsetMS: 1000}
	synced, err := s.Sync(ctx, presentRow(t, f).ID, fix, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getuid() > 0 { // root reads it all the same
		if err := os.Chmod(full, 0); err != nil {
			t.Fatal(err)
		}
		if r := look(); r.ID != synced.ID || r.Sync["original"] == nil {
			t.Fatalf("a file that can't be read ended the fix: %+v", r)
		}
		if err := os.Chmod(full, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if r := look(); r.ID != synced.ID {
		t.Fatalf("an unchanged file got a new row: %+v", r)
	}

	newer := "1\n00:00:05,000 --> 00:00:06,000\nA better one\n\n"
	if err := os.WriteFile(full, []byte(newer), 0o666); err != nil {
		t.Fatal(err)
	}
	r := look()
	if r.ID == synced.ID || r.Origin != "found" || len(r.Sync) != 0 {
		t.Fatalf("the new file: %+v", r)
	}
	var old Subtitle
	if err := database.Get(ctx, f.st.Read(), "subtitles", synced.ID, &old); err != nil || old.State != "replaced" {
		t.Fatalf("the synced row: %v %+v", err, old)
	}
	if synced, err = s.Sync(ctx, r.ID, fix, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UndoSync(ctx, synced.ID, domain.System); err != nil || readText(t, full) != newer {
		t.Fatalf("undo on the new file: %v %q", err, readText(t, full))
	}
}

// A language wished for hearing-impaired stays wished for: syncing the plain
// file another app left there meets nothing new.
func TestService_SyncFoundKeepsTheWish(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	wishAll(t, f, Want{Language: "en", HearingImpaired: HIOnly})
	foundMovieSub(t, f, s)
	wished := func() int {
		t.Helper()
		rows, err := database.Select[Subtitle](ctx, f.st.Read(), "subtitles", "file_id = ? AND place = 'wish'", f.movieFile)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if wished() != 1 {
		t.Fatalf("%d wishes before", wished())
	}
	if _, err := s.Sync(ctx, presentRow(t, f).ID, subtext.Fix{OffsetMS: 1000}, domain.System); err != nil || wished() != 1 {
		t.Fatalf("%v, %d wishes after", err, wished())
	}
}

// A saved Sorani subtitle meets the wish for Kurdish at once, not only after
// the next look at the folder.
func TestService_SavedSoraniMeetsTheKurdishWish(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	wishAll(t, f, Want{Language: "ku"})
	wished := func() int {
		t.Helper()
		rows, err := database.Select[Subtitle](ctx, f.st.Read(), "subtitles", "file_id = ? AND place = 'wish' AND language = 'ku'", f.movieFile)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	if _, err := s.Look(ctx, f.movieFile, domain.System); err != nil || wished() != 1 {
		t.Fatalf("%v, %d wishes before", err, wished())
	}
	fc, err := s.load(ctx, f.movieFile)
	if err != nil {
		t.Fatal(err)
	}
	row := &Subtitle{FileID: f.movieFile, Language: "ckb", Place: "beside", Origin: "fetched", State: "present", Sync: map[string]any{}}
	if _, err := s.save(ctx, fc, row, fakesite.Cue("x", 1000), "srt", DefaultSettings(), nil, domain.System); err != nil || wished() != 0 {
		t.Fatalf("%v, %d wishes after", err, wished())
	}
}

// Of several Sync fixes sent for one subtitle at once, one is done, and a
// refused one lets the next through.
func TestService_SyncOneAtATime(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	full := foundMovieSub(t, f, s)
	id := presentRow(t, f).ID
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.Sync(ctx, id, subtext.Fix{OffsetMS: 1000}, domain.System) })
	}
	wg.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		} else if !errors.Is(err, ErrNotBeside) {
			t.Error(err)
		}
	}
	if text := readText(t, full); done != 1 || !strings.Contains(text, "00:00:02,000 --> 00:00:03,000") || heldWith(t, f, "Hello there") != 1 {
		t.Fatalf("%d done, %d held, %q", done, heldWith(t, f, "Hello there"), text)
	}
	if _, err := s.UndoSync(ctx, presentRow(t, f).ID, domain.System); err != nil {
		t.Fatal(err)
	}
}

// A caller that goes away once the new file is in place, such as a closed
// browser tab, still gets its row and its line in History.
func TestService_SyncCallerGone(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	foundMovieSub(t, f, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	saveCrash = func() error { cancel(); return nil }
	defer func() { saveCrash = nil }()
	if _, err := s.Sync(ctx, presentRow(t, f).ID, subtext.Fix{OffsetMS: 1000}, domain.System); err != nil {
		t.Fatal(err)
	}
	if r := presentRow(t, f); r.Sync["offset_ms"] != 1000.0 || len(eventsOf(t, f.st, EventSynced)) != 1 {
		t.Fatalf("%+v, %d in History", r, len(eventsOf(t, f.st, EventSynced)))
	}
}

// A folder look that comes while a Sync fix is between two steps waits for it.
// Else it would take the fix for one that was cut off, put the old file back
// and lose it to the new one.
func TestService_LookWaitsForSync(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	full := foundMovieSub(t, f, s)
	for _, shift := range []int64{1000, 500} { // the second one meets a row with a proof
		looked, want := make(chan error, 2), 0
		look := func() {
			want++
			go func() { _, err := s.Look(ctx, f.movieFile, domain.System); looked <- err }()
			time.Sleep(200 * time.Millisecond) // long enough for a look that doesn't wait
		}
		saveHoldCrash = func(int) error { look(); return nil } // the old file is away
		saveCrash = func() error { look(); return nil }        // the new one is there, its row isn't
		_, err := s.Sync(ctx, presentRow(t, f).ID, subtext.Fix{OffsetMS: shift}, domain.System)
		saveHoldCrash, saveCrash = nil, nil
		if err != nil || want != 2 {
			t.Fatalf("%v, %d looks", err, want)
		}
		for range want {
			select {
			case err := <-looked:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the look still waits")
			}
		}
		if r := presentRow(t, f); r.Origin != "found" || r.Sync["offset_ms"] != float64(shift) {
			t.Fatalf("after %d ms: %+v", shift, r)
		}
	}
	for _, want := range []string{"00:00:02,000", "00:00:01,000"} {
		if _, err := s.UndoSync(ctx, presentRow(t, f).ID, domain.System); err != nil || !strings.Contains(readText(t, full), want) {
			t.Fatalf("undo to %s: %v, %q", want, err, readText(t, full))
		}
	}
}

// A search that is stopped halfway found out nothing, so History says nothing.
func TestService_StoppedSearchWritesNoLine(t *testing.T) {
	f := newFix(t)
	site := &fakesite.Site{Subs: []fakesite.Sub{{ID: "good", Kind: "movie", Language: "en", Title: "The Lantern", Year: 2010,
		Release: "The.Lantern.2010.1080p.BluRay.x264-GRP", Format: "srt", Text: fakesite.Cue("x", 1000)}}}
	s, _ := svc(t, f, site)
	wishAll(t, f, Want{Language: "en"}, Want{Language: "de"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/download/") {
			cancel()
			<-r.Context().Done()
			return
		}
		site.ServeHTTP(w, r)
	}))
	defer srv.Close()
	if err := f.st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE subtitle_sites SET url = ?", srv.URL); return err }); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Search(ctx, f.movieFile, SearchOptions{}, domain.System)
	if ctx.Err() == nil {
		t.Fatal("the download never came")
	}
	for _, kind := range []string{EventNoneGood, EventFailed} {
		if es := eventsOf(t, f.st, kind); len(es) != 0 {
			t.Errorf("%s: %s", kind, es[0].Summary)
		}
	}
}

// Turn down waits for a Sync fix of the same subtitle. Else it would find no
// file to move aside, and the fix would put one there afterwards.
func TestService_TurnDownWaitsForSync(t *testing.T) {
	f := newFix(t)
	s, _ := svc(t, f, fakesite.Lab())
	ctx := context.Background()
	wishAll(t, f, Want{Language: "en"})
	if _, err := s.Search(ctx, f.movieFile, SearchOptions{}, domain.System); err != nil {
		t.Fatal(err)
	}
	row := presentRow(t, f)
	turned := make(chan error, 1)
	saveHoldCrash = func(int) error {
		go func() { turned <- s.TurnDown(ctx, row.ID, "", domain.System) }()
		time.Sleep(200 * time.Millisecond) // long enough for one that doesn't wait
		return nil
	}
	_, err := s.Sync(ctx, row.ID, subtext.Fix{OffsetMS: 1000}, domain.System)
	saveHoldCrash = nil
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-turned:
		if !errors.Is(err, ErrNotBeside) { // that row is the one from before the fix
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Turn down still waits")
	}
	if r := presentRow(t, f); r.Sync["offset_ms"] != 1000.0 {
		t.Fatalf("%+v", r)
	}
}
