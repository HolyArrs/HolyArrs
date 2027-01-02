package health

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// A books folder is watched like the others. While the books switch is off it
// drops out of the checks, the disks and the Doctor, a warning about it too.
func TestBooksFolderHealth(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	s := gapStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := library.AddFolder(ctx, s, library.FolderInput{Path: dir, Kind: "book"}, nil, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	seen := func() (warned, disk, doctor, counted bool) {
		t.Helper()
		e := gapEngine(s)
		cs, err := e.RunOnly(ctx, "library_folder")
		if err != nil {
			t.Fatal(err)
		}
		ds, err := libraryFolders(ctx, s.Read())
		if err != nil {
			t.Fatal(err)
		}
		fs, err := CheckFolders(ctx, s.Read(), "", 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		in, err := (&StatusHandlers{Store: s, Engine: e}).statusInput(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(cs, func(c domain.HealthCheck) bool { return c.Key == "library_folder:1" && c.State == Error }), len(ds) == 1, len(fs) == 1, *in.Folders == 1
	}
	if warned, disk, doctor, counted := seen(); !warned || !disk || !doctor || !counted {
		t.Fatalf("on: warned %v disk %v doctor %v counted %v", warned, disk, doctor, counted)
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	if warned, disk, doctor, counted := seen(); warned || disk || doctor || counted {
		t.Fatalf("off: warned %v disk %v doctor %v counted %v", warned, disk, doctor, counted)
	}
}

// Walk G5: taking a books folder away raises a health warning and a rescan
// leaves every recorded book file present (nothing is marked deleted or missing).
func TestMissingBooksFolderWarnsAndMarksNothingDeleted(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	s := gapStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	lf, err := library.AddFolder(ctx, s, library.FolderInput{Path: dir, Kind: "book", Label: "Books"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		var eRule int64
		_ = tx.QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"ebook"%' LIMIT 1`).Scan(&eRule)
		res, err := tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, source_ids, metadata_source, keep_up_to_date, new_parts_policy, release_gate, gate_driver, music_types, why_added, artwork, state, tags)
			VALUES ('2026-06-01T00:00:00Z', '{}', '2026-06-01T00:00:00Z', '{}', 'book', 'The Salt Lantern', 'The Salt Lantern', '{"holyarrs":"bk-salt"}', 'holyarrs', 1, 'all', 'released', 'none', '[]', 'by_hand', '[]', 'active', '[]')`)
		if err != nil {
			return err
		}
		tid, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, kind, keep_up_to_date) VALUES ('2026-06-01T00:00:00Z', '{}', '2026-06-01T00:00:00Z', '{}', ?, 'book', 1)`, tid)
		if err != nil {
			return err
		}
		iid, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, keep_up_to_date, is_main, audio_languages, book_format)
			VALUES ('2026-06-01T00:00:00Z', '{}', '2026-06-01T00:00:00Z', '{}', ?, 'Ebook', ?, ?, 'Salt', 1, 1, '[]', 'ebook')`, tid, eRule, lf.ID)
		if err != nil {
			return err
		}
		vid, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, role, size, quality, state, added_at, origin, placed_by)
			VALUES ('2026-06-01T00:00:00Z', '{}', '2026-06-01T00:00:00Z', '{}', ?, 'Salt/The Salt Lantern.epub', 'main', 2048, '{"source":"epub"}', 'present', '2026-06-01T00:00:00Z', 'imported', 'copy')`, vid)
		if err != nil {
			return err
		}
		fid, _ := res.LastInsertId()
		_, err = tx.Exec(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state, file_id)
			VALUES ('2026-06-01T00:00:00Z', '{}', '2026-06-01T00:00:00Z', '{}', ?, ?, 'in_library', ?)`, iid, vid, fid)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	e := gapEngine(s)
	cs, err := e.RunOnly(ctx, "library_folder")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(cs, func(c domain.HealthCheck) bool { return c.Kind == "library_folder" && c.State != OK }) {
		t.Fatalf("expected library_folder warning/error when books folder is missing, got %+v", cs)
	}
	lib := &library.Service{Store: s}
	_, _ = lib.Rescan(ctx, domain.System)
	var present int
	if err := s.Read().QueryRow(`SELECT count(*) FROM files WHERE state = 'present'`).Scan(&present); err != nil || present != 1 {
		t.Fatalf("missing books folder must leave files marked present, got %d (err=%v)", present, err)
	}
}
