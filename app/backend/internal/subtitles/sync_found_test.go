package subtitles

import (
	"context"
	"errors"
	"os"
	"strings"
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
