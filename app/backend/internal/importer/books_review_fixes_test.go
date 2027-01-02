package importer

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
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func slotReason(s mediafiles.Slot) string {
	if s.LastReason == nil {
		return ""
	}
	return *s.LastReason
}

func TestImportBookStopsOnUnsureAndConflictingPartOrder(t *testing.T) {
	ctx := context.Background()

	t.Run("unnumbered parts wait for a decision", func(t *testing.T) {
		fx := seedBookImport(t)
		dlDir := t.TempDir()
		for _, name := range []string{"Storm.mp3", "Opening.mp3", "Harbour.mp3", "Farewell.mp3"} {
			b := bookfiles.Book{
				Title:   strings.TrimSuffix(name, ".mp3"),
				Album:   "The Salt Lantern",
				Authors: []string{"Mara Ellwood"},
				Seconds: 5,
			}
			if err := os.WriteFile(filepath.Join(dlDir, name), bookfiles.Make(".mp3", b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		dlID := fx.makeDownload(t, fx.audioSlotID, dlDir, nil)
		imp, err := fx.im.Import(ctx, dlID, false, domain.System)
		if err != nil {
			t.Fatalf("import err: %v", err)
		}
		if imp.State != "failed" {
			t.Fatalf("expected unnumbered parts to wait (imp.State=failed), got %q", imp.State)
		}
		var sl mediafiles.Slot
		_ = database.Get(ctx, fx.st.Read(), "slots", fx.audioSlotID, &sl)
		if sl.State != mediafiles.SlotNeedsADecision || !strings.Contains(slotReason(sl), "order is a guess") {
			t.Fatalf("slot = %s (%q), want needs_a_decision with order-is-a-guess reason", sl.State, slotReason(sl))
		}
		files, _ := mediafiles.PresentBookFilesOfVersion(ctx, fx.st.Read(), fx.audioVerID)
		if len(files) != 0 {
			t.Fatalf("expected 0 placed files, got %d", len(files))
		}
		// A person can inspect the waiting card and confirm import after looking.
		if got := fx.im.ReviewBook(ctx, dlID); got == "" {
			t.Fatalf("expected ReviewBook to offer the waiting book download")
		}
		res, err := fx.im.ImportReviewBook(ctx, fx.audioSlotID, dlID, false, domain.System)
		if err != nil || res.Outcome != "placed" {
			t.Fatalf("manual confirm import after looking failed: res=%+v err=%v", res, err)
		}
		files, _ = mediafiles.PresentBookFilesOfVersion(ctx, fx.st.Read(), fx.audioVerID)
		if len(files) != 4 {
			t.Fatalf("expected 4 placed parts after manual confirm, got %d", len(files))
		}
	})

	t.Run("conflicting name and tag order waits for a decision", func(t *testing.T) {
		fx := seedBookImport(t)
		dlDir := t.TempDir()
		for i := 1; i <= 4; i++ {
			b := bookfiles.Book{
				Title:   "Chapter",
				Album:   "The Salt Lantern",
				Authors: []string{"Mara Ellwood"},
				Track:   5 - i, // tags say 4..1 while filenames say 01..04
				Seconds: 5,
			}
			name := filepath.Join(dlDir, "Part 0"+string(rune('0'+i))+".mp3")
			if err := os.WriteFile(name, bookfiles.Make(".mp3", b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		dlID := fx.makeDownload(t, fx.audioSlotID, dlDir, nil)
		imp, err := fx.im.Import(ctx, dlID, false, domain.System)
		if err != nil {
			t.Fatalf("import err: %v", err)
		}
		if imp.State != "failed" {
			t.Fatalf("expected conflicting order to wait (imp.State=failed), got %q", imp.State)
		}
		var sl mediafiles.Slot
		_ = database.Get(ctx, fx.st.Read(), "slots", fx.audioSlotID, &sl)
		if sl.State != mediafiles.SlotNeedsADecision || !strings.Contains(slotReason(sl), "two different orders") {
			t.Fatalf("slot = %s (%q), want needs_a_decision with two-different-orders reason", sl.State, slotReason(sl))
		}
	})

	t.Run("parts naming different narrators wait for a decision", func(t *testing.T) {
		fx := seedBookImport(t)
		dlDir := t.TempDir()
		readers := []string{"Imogen Vale", "Oren Pike"}
		for i := 1; i <= 2; i++ {
			b := bookfiles.Book{
				Title:     "Chapter",
				Album:     "The Salt Lantern",
				Authors:   []string{"Mara Ellwood"},
				Narrators: []string{readers[i-1]},
				Track:     i,
				Seconds:   5,
			}
			name := filepath.Join(dlDir, "Part 0"+string(rune('0'+i))+".mp3")
			if err := os.WriteFile(name, bookfiles.Make(".mp3", b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		dlID := fx.makeDownload(t, fx.audioSlotID, dlDir, nil)
		imp, err := fx.im.Import(ctx, dlID, false, domain.System)
		if err != nil {
			t.Fatalf("import err: %v", err)
		}
		if imp.State != "failed" {
			t.Fatalf("expected differing narrators to wait, got %q", imp.State)
		}
		var sl mediafiles.Slot
		_ = database.Get(ctx, fx.st.Read(), "slots", fx.audioSlotID, &sl)
		if sl.State != mediafiles.SlotNeedsADecision || !strings.Contains(slotReason(sl), "different readers") {
			t.Fatalf("slot = %s (%q), want needs_a_decision with different-readers reason", sl.State, slotReason(sl))
		}
	})
}

func TestImportBookComparesContentsWithBookAndPickedEdition(t *testing.T) {
	ctx := context.Background()

	t.Run("epub tagged as wrong book and wrong author waits", func(t *testing.T) {
		fx := seedBookImport(t)
		dlDir := t.TempDir()
		wrong := bookfiles.Book{
			Title:   "A Cookbook of the North",
			Authors: []string{"Hollis Grane"},
		}
		if err := os.WriteFile(filepath.Join(dlDir, "Mara Ellwood - The Salt Lantern.epub"), bookfiles.Make(".epub", wrong), 0o644); err != nil {
			t.Fatal(err)
		}
		dlID := fx.makeDownload(t, fx.ebookSlotID, dlDir, nil)
		imp, err := fx.im.Import(ctx, dlID, false, domain.System)
		if err != nil {
			t.Fatalf("import err: %v", err)
		}
		if imp.State != "failed" {
			t.Fatalf("expected mismatched epub tags to wait, got %q", imp.State)
		}
		var sl mediafiles.Slot
		_ = database.Get(ctx, fx.st.Read(), "slots", fx.ebookSlotID, &sl)
		if sl.State != mediafiles.SlotNeedsADecision {
			t.Fatalf("slot = %s (%q), want needs_a_decision", sl.State, slotReason(sl))
		}
	})

	t.Run("epub with missing tags still imports", func(t *testing.T) {
		fx := seedBookImport(t)
		dlDir := t.TempDir()
		blank := bookfiles.Book{}
		if err := os.WriteFile(filepath.Join(dlDir, "Mara Ellwood - The Salt Lantern.epub"), bookfiles.Make(".epub", blank), 0o644); err != nil {
			t.Fatal(err)
		}
		dlID := fx.makeDownload(t, fx.ebookSlotID, dlDir, nil)
		imp, err := fx.im.Import(ctx, dlID, false, domain.System)
		if err != nil || imp.State != "done" {
			t.Fatalf("expected untagged epub to import, got state=%v err=%v", imp.State, err)
		}
	})

	t.Run("picked audiobook edition refuses wrong narrator and wrong length", func(t *testing.T) {
		fx := seedBookImport(t)
		edSrc := "holyarrs:ed-imogen"
		edLen := 12 * 3600 * 1000 // 12 hours
		err := fx.st.Write(ctx, func(tx *sql.Tx) error {
			if err := mediafiles.SyncBookTx(ctx, tx, fx.titleID, mediafiles.BookDetails{
				EditionsComplete: true,
				Editions: []mediafiles.BookEdition{{
					SourceID:  &edSrc,
					Format:    mediafiles.BookAudiobook,
					Name:      "The Salt Lantern",
					Narrators: []string{"Imogen Vale"},
					LengthMS:  &edLen,
					Preferred: true,
				}},
			}, time.Now().UTC(), domain.System); err != nil {
				return err
			}
			eds, err := mediafiles.BookEditions(ctx, tx, fx.titleID)
			if err != nil || len(eds) == 0 {
				return err
			}
			edID := eds[0].ID
			return mediafiles.SetVersionBookTx(ctx, tx, fx.audioVerID, mediafiles.BookAudiobook, &edID, time.Now().UTC(), domain.System)
		})
		if err != nil {
			t.Fatal(err)
		}

		// Wrong narrator in tags (same length).
		dlWrongReader := t.TempDir()
		bReader := bookfiles.Book{
			Title:     "The Salt Lantern",
			Authors:   []string{"Mara Ellwood"},
			Narrators: []string{"Oren Pike"},
			Seconds:   12 * 3600,
		}
		if err := os.WriteFile(filepath.Join(dlWrongReader, "The Salt Lantern.m4b"), bookfiles.Make(".m4b", bReader), 0o644); err != nil {
			t.Fatal(err)
		}
		dl1 := fx.makeDownload(t, fx.audioSlotID, dlWrongReader, nil)
		imp1, err := fx.im.Import(ctx, dl1, false, domain.System)
		if err != nil || imp1.State != "failed" {
			t.Fatalf("wrong narrator should wait: state=%v err=%v", imp1.State, err)
		}
		var sl mediafiles.Slot
		_ = database.Get(ctx, fx.st.Read(), "slots", fx.audioSlotID, &sl)
		if sl.State != mediafiles.SlotNeedsADecision || !strings.Contains(slotReason(sl), "Oren Pike") {
			t.Fatalf("wrong narrator slot = %s (%q)", sl.State, slotReason(sl))
		}

		// Wrong length (2h vs 12h) with right narrator.
		dlWrongLen := t.TempDir()
		bLen := bookfiles.Book{
			Title:     "The Salt Lantern",
			Authors:   []string{"Mara Ellwood"},
			Narrators: []string{"Imogen Vale"},
			Seconds:   2 * 3600,
		}
		if err := os.WriteFile(filepath.Join(dlWrongLen, "The Salt Lantern.m4b"), bookfiles.Make(".m4b", bLen), 0o644); err != nil {
			t.Fatal(err)
		}
		dl2 := fx.makeDownload(t, fx.audioSlotID, dlWrongLen, nil)
		imp2, err := fx.im.Import(ctx, dl2, false, domain.System)
		if err != nil || imp2.State != "failed" {
			t.Fatalf("wrong length should wait: state=%v err=%v", imp2.State, err)
		}
		_ = database.Get(ctx, fx.st.Read(), "slots", fx.audioSlotID, &sl)
		if sl.State != mediafiles.SlotNeedsADecision || !strings.Contains(slotReason(sl), "length") {
			t.Fatalf("wrong length slot = %s (%q)", sl.State, slotReason(sl))
		}
	})
}

func TestImportBookSecondNarrationGetsDistinctFolder(t *testing.T) {
	ctx := context.Background()
	fx := seedBookImport(t)

	// Add a second audiobook Version (second narration) with the same initial folder name.
	var secondVerID, secondSlotID int64
	err := fx.st.Write(ctx, func(tx *sql.Tx) error {
		var firstVer mediafiles.Version
		if err := database.Get(ctx, tx, "versions", fx.audioVerID, &firstVer); err != nil {
			return err
		}
		var firstSlot mediafiles.Slot
		if err := database.Get(ctx, tx, "slots", fx.audioSlotID, &firstSlot); err != nil {
			return err
		}
		ed1, ed2 := "holyarrs:ed-imogen", "holyarrs:ed-cast"
		if err := mediafiles.SyncBookTx(ctx, tx, fx.titleID, mediafiles.BookDetails{
			EditionsComplete: true,
			Editions: []mediafiles.BookEdition{
				{SourceID: &ed1, Format: mediafiles.BookAudiobook, Name: "The Salt Lantern", Narrators: []string{"Imogen Vale"}, Preferred: true},
				{SourceID: &ed2, Format: mediafiles.BookAudiobook, Name: "The Salt Lantern (Full Cast)", Narrators: []string{"Oren Pike", "Lucia Marsh"}},
			},
		}, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		eds, err := mediafiles.BookEditions(ctx, tx, fx.titleID)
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
		if err := mediafiles.SetVersionBookTx(ctx, tx, fx.audioVerID, mediafiles.BookAudiobook, &id1, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		v2 := mediafiles.Version{
			TitleID: fx.titleID, Label: "Full Cast", PickRulesID: firstVer.PickRulesID,
			LibraryFolderID: firstVer.LibraryFolderID, FolderName: firstVer.FolderName,
			KeepUpToDate: true, AudioLanguages: []string{},
		}
		if secondVerID, err = database.Insert(tx, "versions", &v2, domain.System); err != nil {
			return err
		}
		if err := mediafiles.SetVersionBookTx(ctx, tx, secondVerID, mediafiles.BookAudiobook, &id2, time.Now().UTC(), domain.System); err != nil {
			return err
		}
		secondSlotID, err = database.Insert(tx, "slots", &mediafiles.Slot{
			ItemID: firstSlot.ItemID, VersionID: secondVerID, State: mediafiles.SlotDownloading,
		}, domain.System)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Import first narration.
	dlDir1 := t.TempDir()
	b1 := bookfiles.Book{Title: "The Salt Lantern", Authors: []string{"Mara Ellwood"}, Narrators: []string{"Imogen Vale"}, Seconds: 60}
	if err := os.WriteFile(filepath.Join(dlDir1, "The Salt Lantern.m4b"), bookfiles.Make(".m4b", b1), 0o644); err != nil {
		t.Fatal(err)
	}
	dl1 := fx.makeDownload(t, fx.audioSlotID, dlDir1, nil)
	if imp, err := fx.im.Import(ctx, dl1, false, domain.System); err != nil || imp.State != "done" {
		t.Fatalf("first narration import failed: state=%v err=%v", imp.State, err)
	}

	// Import second narration: must land in its own [Full Cast] folder without colliding.
	dlDir2 := t.TempDir()
	b2 := bookfiles.Book{Title: "The Salt Lantern", Authors: []string{"Mara Ellwood"}, Narrators: []string{"Oren Pike", "Lucia Marsh"}, Seconds: 60}
	if err := os.WriteFile(filepath.Join(dlDir2, "The Salt Lantern.m4b"), bookfiles.Make(".m4b", b2), 0o644); err != nil {
		t.Fatal(err)
	}
	dl2 := fx.makeDownload(t, secondSlotID, dlDir2, nil)
	imp2, err := fx.im.Import(ctx, dl2, false, domain.System)
	if err != nil || imp2.State != "done" {
		var sl mediafiles.Slot
		_ = database.Get(ctx, fx.st.Read(), "slots", secondSlotID, &sl)
		t.Fatalf("second narration import failed: state=%v err=%v slot=%s (%q)", imp2.State, err, sl.State, slotReason(sl))
	}
	files1, _ := mediafiles.PresentBookFilesOfVersion(ctx, fx.st.Read(), fx.audioVerID)
	files2, _ := mediafiles.PresentBookFilesOfVersion(ctx, fx.st.Read(), secondVerID)
	if len(files1) != 1 || len(files2) != 1 {
		t.Fatalf("expected 1 file per narration, got %d and %d", len(files1), len(files2))
	}
	if files1[0].RelativePath == files2[0].RelativePath || !strings.Contains(files2[0].RelativePath, "[Full Cast]") {
		t.Fatalf("paths collided or missing label: v1=%q v2=%q", files1[0].RelativePath, files2[0].RelativePath)
	}
}
