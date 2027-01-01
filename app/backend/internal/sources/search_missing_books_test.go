package sources

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestHandleSearchMissingBooksSkipsNotOutYetAndRespectsSwitch(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	f := seed(t, "http://127.0.0.1:1/api")
	ctx := context.Background()

	var wantedSlot, betterSlot, notOutSlot int64
	if err := f.s.Write(ctx, func(tx *sql.Tx) error {
		lf := &mediafiles.LibraryFolder{Kind: "book", Path: t.TempDir(), Label: "Books", Health: "ok", SameDiskAs: []int64{}}
		fid, err := database.Insert(tx, "library_folders", lf, domain.System)
		if err != nil {
			return err
		}
		ebRule, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookEbook)
		if err != nil {
			return err
		}
		auRule, err := mediafiles.DefaultBookRulesID(ctx, tx, mediafiles.BookAudiobook)
		if err != nil {
			return err
		}
		ti := &mediafiles.Title{
			Kind: "book", Name: "The Glass Harbour", SortName: "Glass Harbour", State: "active", Status: "released",
			KeepUpToDate: true, MetadataSource: "holyarrs", NewPartsPolicy: "none",
			ReleaseGate: "released", GateDriver: "none", WhyAdded: "by_hand", SourceIDs: map[string]string{"holyarrs": "bk-glass"},
		}
		tid, err := database.Insert(tx, "titles", ti, domain.System)
		if err != nil {
			return err
		}
		itName := "The Glass Harbour"
		it := &mediafiles.Item{TitleID: tid, Kind: "book", Name: &itName, KeepUpToDate: true}
		iid, err := database.Insert(tx, "items", it, domain.System)
		if err != nil {
			return err
		}
		mkVerSlot := func(label, format string, ruleID int64, state mediafiles.SlotState, isMain bool) (int64, error) {
			v := &mediafiles.Version{
				TitleID: tid, Label: label, BookFormat: format, PickRulesID: ruleID,
				LibraryFolderID: fid, FolderName: "Glass Harbour [" + label + "]", KeepUpToDate: true,
				IsMain: isMain, AudioLanguages: []string{},
			}
			vid, err := database.Insert(tx, "versions", v, domain.System)
			if err != nil {
				return 0, err
			}
			sl := &mediafiles.Slot{ItemID: iid, VersionID: vid, State: state}
			return database.Insert(tx, "slots", sl, domain.System)
		}
		if wantedSlot, err = mkVerSlot("Ebook", "ebook", ebRule, mediafiles.SlotWanted, true); err != nil {
			return err
		}
		if betterSlot, err = mkVerSlot("Ebook 2", "ebook", ebRule, mediafiles.SlotBetterWanted, false); err != nil {
			return err
		}
		if notOutSlot, err = mkVerSlot("Audiobook", "audiobook", auRule, mediafiles.SlotNotOutYet, false); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 1. which=missing searches ONLY wantedSlot (never notOutSlot or betterSlot).
	sr := &Searcher{Store: f.s}
	runKind(t, f, sr, jobs.KindSearchMissing, nil, map[string]any{"which": "missing", "kind": "book"})
	js, err := database.Select[domain.Job](ctx, f.s.Read(), "jobs", "kind = ?", jobs.KindSearchSlot)
	if err != nil {
		t.Fatal(err)
	}
	if len(js) != 1 || js[0].Subject == nil || js[0].Subject.ID != wantedSlot {
		t.Fatalf("which=missing: expected only wantedSlot %d, got %+v", wantedSlot, js)
	}

	// 2. which=better searches ONLY betterSlot (never notOutSlot).
	_ = f.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM jobs WHERE kind = ?", jobs.KindSearchSlot)
		return err
	})
	runKind(t, f, sr, jobs.KindSearchMissing, nil, map[string]any{"which": "better", "kind": "book"})
	js, err = database.Select[domain.Job](ctx, f.s.Read(), "jobs", "kind = ?", jobs.KindSearchSlot)
	if err != nil {
		t.Fatal(err)
	}
	if len(js) != 1 || js[0].Subject == nil || js[0].Subject.ID != betterSlot {
		t.Fatalf("which=better: expected only betterSlot %d (not %d), got %+v", betterSlot, notOutSlot, js)
	}

	// 3. BetterWanted(kind="book") returns the title (even though betterSlot is on a non-main Version!).
	bids, err := mediafiles.BetterWanted(ctx, f.s.Read(), "book", true)
	if err != nil || len(bids) != 1 {
		t.Fatalf("BetterWanted(book): expected 1 title, got %v err=%v", bids, err)
	}

	// 4. With books switch off, search_missing queues zero jobs for books.
	t.Setenv("HOLYARRS_FLAGS", "")
	_ = f.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM jobs WHERE kind = ?", jobs.KindSearchSlot)
		return err
	})
	runKind(t, f, sr, jobs.KindSearchMissing, nil, map[string]any{"which": "missing", "kind": "book"})
	js, err = database.Select[domain.Job](ctx, f.s.Read(), "jobs", "kind = ?", jobs.KindSearchSlot)
	if err != nil {
		t.Fatal(err)
	}
	if len(js) != 0 {
		t.Fatalf("with books off, expected 0 book search jobs, got %+v", js)
	}

	// 5. With books switch on and missing_search_books=false, bulk missing searches skip books;
	// saving search settings with books off leaves missing_search_books preserved.
	t.Setenv("HOLYARRS_FLAGS", "books")
	h := &Handlers{Store: f.s}
	st, err := h.readSearchSettings(ctx)
	if err != nil || st.MissingSearchBooks == nil || !*st.MissingSearchBooks {
		t.Fatalf("default missing_search_books: st=%+v err=%v", st, err)
	}
	off := false
	st.MissingSearchBooks = &off
	if err := f.s.Write(ctx, func(tx *sql.Tx) error { return saveSearchSettings(tx, st, domain.System, time.Now().UTC()) }); err != nil {
		t.Fatal(err)
	}
	runKind(t, f, sr, jobs.KindSearchMissing, nil, map[string]any{"which": "missing", "kind": "book"})
	js, err = database.Select[domain.Job](ctx, f.s.Read(), "jobs", "kind = ?", jobs.KindSearchSlot)
	if err != nil {
		t.Fatal(err)
	}
	if len(js) != 0 {
		t.Fatalf("with missing_search_books=false, expected 0 book search jobs, got %+v", js)
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	stOff, err := h.readSearchSettings(ctx)
	if err != nil || stOff.MissingSearchBooks != nil {
		t.Fatalf("with books off, expected nil missing_search_books, got %+v err=%v", stOff.MissingSearchBooks, err)
	}
	if err := f.s.Write(ctx, func(tx *sql.Tx) error { return saveSearchSettings(tx, stOff, domain.System, time.Now().UTC()) }); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOLYARRS_FLAGS", "books")
	stBack, err := h.readSearchSettings(ctx)
	if err != nil || stBack.MissingSearchBooks == nil || *stBack.MissingSearchBooks {
		t.Fatalf("expected missing_search_books=false preserved across switch-off save, got %+v err=%v", stBack.MissingSearchBooks, err)
	}
}
