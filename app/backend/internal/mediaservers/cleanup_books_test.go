package mediaservers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func addCleanupBook(t *testing.T, st *database.Store, lfID int64, root, name string, addedAt time.Time, withEbook bool, audioParts int) (titleID, ebookVID, audioVID int64, epubPath string, audioBytes int64) {
	t.Helper()
	ctx := context.Background()
	folder := name
	dir := filepath.Join(root, folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var epubSize int64
	if withEbook {
		epubPath = filepath.Join(dir, name+".epub")
		data := []byte("fake epub content for " + name)
		if err := os.WriteFile(epubPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
		epubSize = int64(len(data))
	}
	partFiles := make([]string, audioParts)
	partSizes := make([]int64, audioParts)
	for i := 0; i < audioParts; i++ {
		rel := fmt.Sprintf("%s/Part %02d.mp3", folder, i+1)
		full := filepath.Join(root, rel)
		payload := make([]byte, 1024)
		payload[0] = byte(i + 1)
		if err := os.WriteFile(full, payload, 0o644); err != nil {
			t.Fatal(err)
		}
		partFiles[i] = rel
		partSizes[i] = int64(len(payload))
		audioBytes += int64(len(payload))
	}

	ts := database.FormatTime(addedAt)
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var ebookRuleID, audioRuleID int64
		_ = tx.QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"ebook"%' LIMIT 1`).Scan(&ebookRuleID)
		_ = tx.QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"audiobook"%' LIMIT 1`).Scan(&audioRuleID)

		res, err := tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, keep_up_to_date, new_parts_policy, release_gate, gate_driver, music_types, why_added, artwork, state, tags)
			VALUES (?, '{}', ?, '{}', 'book', ?, ?, '{}', 'holyarrs', 1, 'all', 'released', 'none', '[]', 'by_hand', '[]', 'active', '[]')`, ts, ts, name, name)
		if err != nil {
			return err
		}
		titleID, _ = res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, kind, keep_up_to_date) VALUES (?, '{}', ?, '{}', ?, 'book', 1)`, ts, ts, titleID)
		if err != nil {
			return err
		}
		itemID, _ := res.LastInsertId()

		if withEbook {
			res, err = tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, keep_up_to_date, is_main, audio_languages, book_format)
				VALUES (?, '{}', ?, '{}', ?, 'Ebook', ?, ?, ?, 1, 1, '[]', 'ebook')`, ts, ts, titleID, ebookRuleID, lfID, folder)
			if err != nil {
				return err
			}
			ebookVID, _ = res.LastInsertId()
			res, err = tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, role, size, quality, state, added_at, origin, placed_by)
				VALUES (?, '{}', ?, '{}', ?, ?, 'main', ?, '{}', 'present', ?, 'imported', 'copy')`, ts, ts, ebookVID, folder+"/"+name+".epub", epubSize, ts)
			if err != nil {
				return err
			}
			fID, _ := res.LastInsertId()
			if _, err = tx.Exec(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state, file_id) VALUES (?, '{}', ?, '{}', ?, ?, 'in_library', ?)`, ts, ts, itemID, ebookVID, fID); err != nil {
				return err
			}
		}

		if audioParts > 0 {
			isMain := 0
			if !withEbook {
				isMain = 1
			}
			res, err = tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, keep_up_to_date, is_main, audio_languages, book_format)
				VALUES (?, '{}', ?, '{}', ?, 'Audiobook', ?, ?, ?, 1, ?, '[]', 'audiobook')`, ts, ts, titleID, audioRuleID, lfID, folder, isMain)
			if err != nil {
				return err
			}
			audioVID, _ = res.LastInsertId()
			var parentID int64
			for i, rel := range partFiles {
				var pArg any
				if i > 0 {
					pArg = parentID
				}
				res, err = tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, parent_file_id, relative_path, role, size, quality, media_info, state, added_at, origin, placed_by)
					VALUES (?, '{}', ?, '{}', ?, ?, ?, 'main', ?, '{}', ?, 'present', ?, 'imported', 'copy')`, ts, ts, audioVID, pArg, rel, partSizes[i], fmt.Sprintf(`{"part":%d}`, i+1), ts)
				if err != nil {
					return err
				}
				fID, _ := res.LastInsertId()
				if i == 0 {
					parentID = fID
				}
			}
			if _, err = tx.Exec(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state, file_id) VALUES (?, '{}', ?, '{}', ?, ?, 'in_library', ?)`, ts, ts, itemID, audioVID, parentID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return titleID, ebookVID, audioVID, epubPath, audioBytes
}

func TestBookAudiobookCleanupPreviewAndRunLeavesEbookIntact(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	root := filepath.Join(t.TempDir(), "books")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	lf, err := library.AddFolder(ctx, st, library.FolderInput{Path: root, Kind: "book", Label: "Books"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	// Target book: shared folder holding BOTH an ebook and an 80-part audiobook added 60 days ago.
	titleID, _, audioVID, epubPath, audioBytes := addCleanupBook(t, st, lf.ID, root, "The Drowned Observatory", now.AddDate(0, 0, -60), true, 80)
	epubBefore, err := os.ReadFile(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	epubSum := sha256.Sum256(epubBefore)

	// Three newer audiobooks so 1 of 4 <= 25% (not held back by tooWide).
	for i := 1; i <= 3; i++ {
		addCleanupBook(t, st, lf.ID, root, fmt.Sprintf("Recent Book %d", i), now.AddDate(0, 0, -5), false, 2)
	}

	lib := &library.Service{Store: st, Now: func() time.Time { return now }}
	cl := &Cleanup{Store: st, Remove: lib.Remove, RemoveEpisodes: lib.RemoveEpisodes, StopVersion: lib.StopVersion, Now: lib.Now}

	days := 30
	rule := CleanupRule{
		Name:            "Old audiobooks",
		Kind:            "book",
		AppliesTo:       "audiobooks",
		LibraryFolderID: &lf.ID,
		Conditions:      CleanupConditions{AddedUnwatchedDays: &days},
		GraceDays:       0,
		State:           "preview",
	}
	if err := CheckRule(rule, false); err != nil {
		t.Fatalf("CheckRule book without watch history: %v", err)
	}

	// Preview counts 1 book of 80 parts with its full 80-part byte size.
	prev, err := cl.Preview(ctx, rule)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(prev.Matches) != 1 || prev.FolderTitles != 4 || prev.TooWide {
		t.Fatalf("unexpected preview: matches=%d folder_titles=%d too_wide=%v", len(prev.Matches), prev.FolderTitles, prev.TooWide)
	}
	m := prev.Matches[0]
	if m.TitleID != titleID || m.VersionID != audioVID || m.BookFormat != "audiobook" || m.Parts != 80 || m.Bytes != audioBytes || prev.Bytes != audioBytes {
		t.Fatalf("preview match mismatch: got %+v want 80 parts / %d bytes", m, audioBytes)
	}

	// Save rule, stamp preview, turn on, and run.
	if err := insertCleanupRule(ctx, st, &rule, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := stampCleanupPreview(ctx, st, rule, now); err != nil {
		t.Fatal(err)
	}
	rule.State = "on"
	if err := updateCleanupRule(ctx, st, &rule, domain.System); err != nil {
		t.Fatal(err)
	}
	res, err := cl.Run(ctx, domain.Actor{Kind: "job"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.RemovedBookCopies != 1 || len(res.Stopped) != 0 {
		t.Fatalf("Run result: %+v", res)
	}

	// Verify ONLY the audiobook is gone while the ebook stays untouched on disk.
	copies, err := mediafiles.BookCopies(ctx, st.Read(), titleID)
	if err != nil {
		t.Fatal(err)
	}
	var ebookCopy, audioCopy *mediafiles.BookCopy
	for i := range copies {
		switch copies[i].BookFormat {
		case "ebook":
			ebookCopy = &copies[i]
		case "audiobook":
			audioCopy = &copies[i]
		}
	}
	if ebookCopy == nil || ebookCopy.SlotState != mediafiles.SlotInLibrary || !ebookCopy.KeepUpToDate {
		t.Fatalf("expected ebook copy intact in library, got %+v", ebookCopy)
	}
	if audioCopy == nil || audioCopy.SlotState == mediafiles.SlotInLibrary || audioCopy.KeepUpToDate {
		t.Fatalf("expected audiobook copy stopped and emptied, got %+v", audioCopy)
	}
	var presentAudio int
	if err := st.Read().QueryRow(`SELECT count(*) FROM files WHERE version_id = ? AND state = 'present'`, audioVID).Scan(&presentAudio); err != nil || presentAudio != 0 {
		t.Fatalf("expected 0 present audiobook files, got %d err=%v", presentAudio, err)
	}
	epubAfter, err := os.ReadFile(epubPath)
	if err != nil {
		t.Fatalf("ebook missing from disk: %v", err)
	}
	if sha256.Sum256(epubAfter) != epubSum {
		t.Fatal("ebook file contents changed")
	}
	for i := 1; i <= 80; i++ {
		if _, err := os.Stat(filepath.Join(root, "The Drowned Observatory", fmt.Sprintf("Part %02d.mp3", i))); !os.IsNotExist(err) {
			t.Fatalf("audiobook part %02d still on disk", i)
		}
	}

	// Switch off: book rule is hidden from GET /api/v1/library/cleanup-rules and refused on create.
	t.Setenv("HOLYARRS_FLAGS", "")
	if err := CheckRule(rule, false); err == nil {
		t.Fatal("expected CheckRule to refuse book rule when switch is off")
	}
	h := &Handlers{Store: st, Cleanup: cl}
	mux := http.NewServeMux()
	h.cleanupRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/library/cleanup-rules", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list rules off: %d", rec.Code)
	}
	var listed struct {
		Rules []CleanupRule `json:"rules"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if len(listed.Rules) != 0 {
		t.Fatalf("expected 0 rules when books switch is off, got %+v", listed.Rules)
	}
}
