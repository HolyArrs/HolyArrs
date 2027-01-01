package library

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const firstFile = "SELECT f.relative_path || ' of ' || (SELECT count(*) FROM files c WHERE c.parent_file_id = f.id) FROM slots s JOIN files f ON f.id = s.file_id WHERE s.version_id = ?"

// parts puts an audiobook of n files on disk and in the Library, the last
// part's row written first.
func (r *bookRig) parts(titleID int64, format string, n int) (version int64) {
	r.t.Helper()
	db := r.Store.Read()
	var slot int64
	var folder string
	if err := db.QueryRow("SELECT v.id, s.id, v.folder_name FROM versions v JOIN slots s ON s.version_id = v.id WHERE v.title_id = ? AND v.book_format = ?", titleID, format).Scan(&version, &slot, &folder); err != nil {
		r.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.root, folder), 0o755); err != nil {
		r.t.Fatal(err)
	}
	err := r.Store.Write(r.ctx, func(tx *sql.Tx) error {
		var last int64
		for i := n; i > 0; i-- {
			rel := fmt.Sprintf("%s/Part %d.mp3", folder, i)
			if err := os.WriteFile(filepath.Join(r.root, rel), []byte(fmt.Sprint("part ", i)), 0o644); err != nil {
				return err
			}
			f := mediafiles.File{SlotIDs: []int64{slot}, VersionID: version, RelativePath: rel, Size: 100, AddedAt: r.now(), Languages: []string{},
				MediaInfo: map[string]any{mediafiles.BookPartKey: i, mediafiles.BookLengthKey: 1000}, Origin: "adopted", PlacedBy: "none", Role: "main", State: "present"}
			if err := mediafiles.SaveBookFileTx(r.ctx, tx, r.folderID(), &f, r.now(), domain.System); err != nil {
				return err
			}
			last = f.ID
		}
		if _, err := tx.Exec("UPDATE slots SET file_id = ?, state = 'in_library' WHERE id = ?", last, slot); err != nil {
			return err
		}
		return mediafiles.SetBookFirstFileTx(r.ctx, tx, version)
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return version
}

func (r *bookRig) folderID() (id int64) {
	r.t.Helper()
	if err := r.Store.Read().QueryRow("SELECT id FROM library_folders WHERE path = ?", r.root).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *bookRig) exec(query string, args ...any) {
	r.t.Helper()
	if err := r.Store.Write(r.ctx, func(tx *sql.Tx) error { _, err := tx.Exec(query, args...); return err }); err != nil {
		r.t.Fatal(err)
	}
}

// An audiobook of many files is one book: its parts are in order, count in its
// size, are no leftovers, and losing the first one's row or file drops none of
// the others.
func TestAudiobookOfManyFiles(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", both())
	v := r.parts(id, "audiobook", 80)
	folder := "Mara Ellwood/The Salt Lantern (2026) [Audiobook]/"
	r.want("the first file", folder+"Part 1.mp3 of 79", firstFile, v)
	check := func(what string, files, missing int, first string) {
		t.Helper()
		got, err := mediafiles.BookFilesOf(r.ctx, r.Store.Read(), v)
		if err != nil || len(got.Files) != files || got.Missing != missing || got.LengthMS != int64(files)*1000 || got.Files[0].RelativePath != folder+first {
			t.Fatalf("%s: %d files from %s, %d missing, %d ms, %v", what, len(got.Files), got.Files[0].RelativePath, got.Missing, got.LengthMS, err)
		}
		for i := 1; i < len(got.Files); i++ {
			if got.Files[i].BookPart() <= got.Files[i-1].BookPart() {
				t.Fatalf("%s: %s after %s", what, got.Files[i].RelativePath, got.Files[i-1].RelativePath)
			}
		}
		if n, err := mediafiles.TitleSize(r.ctx, r.Store.Read(), id); err != nil || n != int64(files-missing)*100 {
			t.Errorf("%s: the size is %d, %v", what, n, err)
		}
		if left, err := mediafiles.TitleLeftovers(r.ctx, r.Store.Read(), id); err != nil || len(left) != 0 {
			t.Errorf("%s: %d leftovers, %v", what, len(left), err)
		}
	}
	check("all there", 80, 0, "Part 1.mp3")

	r.exec("DELETE FROM files WHERE relative_path = ?", folder+"Part 1.mp3")
	r.want("without the first row", folder+"Part 2.mp3 of 78", firstFile, v)
	check("without the first row", 79, 0, "Part 2.mp3")

	var second mediafiles.File
	files, err := mediafiles.BookFilesOf(r.ctx, r.Store.Read(), v)
	if err != nil {
		t.Fatal(err)
	}
	second = files.Files[0]
	if err := r.setFileState(r.ctx, second, "missing", domain.System); err != nil {
		t.Fatal(err)
	}
	r.want("the first is missing", folder+"Part 3.mp3 of 78", firstFile, v)
	check("the first is missing", 79, 1, "Part 2.mp3")
	if err := r.setFileState(r.ctx, second, "present", domain.System); err != nil {
		t.Fatal(err)
	}
	r.want("it is back", folder+"Part 2.mp3 of 78", firstFile, v)

	r.exec("DELETE FROM files WHERE version_id = ?", v)
	r.want("all gone", "0", "SELECT count(*) FROM files WHERE version_id = ?", v)
	r.want("the Slot has none", "none", "SELECT coalesce(file_id, 'none') FROM slots WHERE version_id = ?", v)
}

// A deleted audiobook comes back whole from Recently deleted, whatever the
// order its parts are put back in, and the ebook never notices.
func TestAudiobookBackFromRecentlyDeleted(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", both())
	v := r.parts(id, "audiobook", 12)
	if _, err := r.StopVersion(r.ctx, id, v, RemoveChoice{DeleteFiles: true}, true, domain.System); err != nil {
		t.Fatal(err)
	}
	// Deleting a 12-part audiobook emits ONE grouped file_held event, not 12.
	heldEvs, _, err := r.Store.Events(r.ctx, database.EventFilter{TitleID: id, Kinds: []string{domain.EventFileHeld}})
	if err != nil || len(heldEvs) != 1 {
		t.Fatalf("expected 1 grouped file_held event for 12-part audiobook, got %d err=%v", len(heldEvs), err)
	}
	if got, _ := heldEvs[0].Data["count"].(float64); int(got) != 12 {
		t.Fatalf("grouped file_held count = %v, want 12", heldEvs[0].Data["count"])
	}
	held, err := r.HeldFiles(r.ctx, id)
	if err != nil || len(held) != 12 {
		t.Fatalf("%d held files, %v", len(held), err)
	}
	for _, h := range held {
		if h.Copy == "" || h.Copy != held[0].Copy {
			t.Errorf("%s is of copy %q, the first of %q", h.Path, h.Copy, held[0].Copy)
		}
	}
	r.clock = r.clock.Add(time.Minute)
	var ids []int64
	for _, h := range held {
		ids = append(ids, h.ID)
	}
	if _, _, err := r.RestoreHeld(r.ctx, ids, "", domain.System); err != nil {
		t.Fatal(err)
	}
	r.want("the first file", "Mara Ellwood/The Salt Lantern (2026) [Audiobook]/Part 1.mp3 of 11", firstFile, v)
	r.want("all back", "12", "SELECT count(*) FROM files WHERE state = 'present'")
}
