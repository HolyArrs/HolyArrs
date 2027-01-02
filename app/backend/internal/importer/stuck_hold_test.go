package importer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func seedStuckHoldFile(t *testing.T, s *database.Store, relPath string, size int64) (titleID, fileID int64) {
	t.Helper()
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		var pr int64
		if err := tx.QueryRow("SELECT id FROM pick_rules ORDER BY id LIMIT 1").Scan(&pr); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO library_folders (created_at, created_by, updated_at, updated_by, label, kind, path, health)
			VALUES ('2026-01-01T00:00:00Z', 'sys', '2026-01-01T00:00:00Z', 'sys', 'Lib', 'movie', '/lib', 'ok')`); err != nil {
			return err
		}
		var lfID int64
		if err := tx.QueryRow("SELECT id FROM library_folders WHERE path = '/lib'").Scan(&lfID); err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, metadata_source, why_added, state, keep_up_to_date)
			VALUES ('2026-01-01T00:00:00Z', 'sys', '2026-01-01T00:00:00Z', 'sys', 'movie', 'M', 'm', 'tmdb', 'by_hand', 'active', 1)`)
		if err != nil {
			return err
		}
		titleID, _ = res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, keep_up_to_date)
			VALUES ('2026-01-01T00:00:00Z', 'sys', '2026-01-01T00:00:00Z', 'sys', ?, 'Main', ?, ?, 'M', 1, 1)`, titleID, pr, lfID)
		if err != nil {
			return err
		}
		verID, _ := res.LastInsertId()
		res, err = tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, size, state, role, origin, placed_by, added_at)
			VALUES ('2026-01-01T00:00:00Z', 'sys', '2026-01-01T00:00:00Z', 'sys', ?, ?, ?, 'missing', 'main', 'adopted', 'move', '2026-01-01T00:00:00Z')`, verID, relPath, size)
		if err != nil {
			return err
		}
		fileID, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return titleID, fileID
}

func TestRecordStuckHoldUpdatesSizeAndHandlesMissingFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	im := &Importer{Store: s}
	libPath := t.TempDir()

	// Existing held file updates the stored size from disk.
	held := filepath.Join(libPath, HoldingDir, "2026-01-01", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(held), 0o750); err != nil {
		t.Fatal(err)
	}
	wantBytes := []byte("0123456789abcdef")
	if err := os.WriteFile(held, wantBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	titleID, fileID := seedStuckHoldFile(t, s, "movie.mkv", 1)
	if err := im.RecordStuckHold(ctx, libPath, titleID, mediafiles.File{ID: fileID, RelativePath: "movie.mkv"}, held, errors.New("place taken"), domain.Actor{}); err != nil {
		t.Fatalf("RecordStuckHold existing: %v", err)
	}
	var gotSize int64
	if err := s.Read().QueryRow("SELECT size FROM files WHERE id = ?", fileID).Scan(&gotSize); err != nil {
		t.Fatal(err)
	}
	if gotSize != int64(len(wantBytes)) {
		t.Fatalf("got size %d, want %d", gotSize, len(wantBytes))
	}

	// Missing held file still records the stuck hold without failing or overwriting size.
	missingHeld := filepath.Join(libPath, HoldingDir, "2026-01-01", "gone.mkv")
	titleID2, fileID2 := seedStuckHoldFile(t, s, "gone.mkv", 42)
	if err := im.RecordStuckHold(ctx, libPath, titleID2, mediafiles.File{ID: fileID2, RelativePath: "gone.mkv"}, missingHeld, errors.New("place taken"), domain.Actor{}); err != nil {
		t.Fatalf("RecordStuckHold missing: %v", err)
	}
	if err := s.Read().QueryRow("SELECT size FROM files WHERE id = ?", fileID2).Scan(&gotSize); err != nil {
		t.Fatal(err)
	}
	if gotSize != 42 {
		t.Fatalf("missing held file changed size to %d, want 42", gotSize)
	}
}

// A slow drive must not hold up other writes: the size is read before the write
// waits its turn. The held file goes away while it waits, so only a size read
// up front is stored.
func TestRecordStuckHoldReadsSizeBeforeItsWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	libPath := t.TempDir()
	held := filepath.Join(libPath, "held.mkv")
	if err := os.WriteFile(held, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	titleID, fileID := seedStuckHoldFile(t, s, "movie.mkv", 1)

	busy, free := make(chan struct{}), make(chan struct{})
	other, done := make(chan error, 1), make(chan error, 1)
	go func() {
		other <- s.Write(ctx, func(*sql.Tx) error { close(busy); <-free; return nil })
	}()
	<-busy
	go func() {
		done <- (&Importer{Store: s}).RecordStuckHold(ctx, libPath, titleID, mediafiles.File{ID: fileID, RelativePath: "movie.mkv"}, held, errors.New("place taken"), domain.Actor{})
	}()
	waitForQueuedStuckHold(t)
	if err := os.Remove(held); err != nil {
		t.Fatal(err)
	}
	close(free)
	if err := errors.Join(<-other, <-done); err != nil {
		t.Fatal(err)
	}
	var size int64
	if err := s.Read().QueryRow("SELECT size FROM files WHERE id = ?", fileID).Scan(&size); err != nil {
		t.Fatal(err)
	}
	if size != 10 {
		t.Fatalf("size %d, want 10: the held file was read inside the write", size)
	}
}

// waitForQueuedStuckHold waits until the test above has its RecordStuckHold in
// line for the writer.
func waitForQueuedStuckHold(t *testing.T) {
	t.Helper()
	buf := make([]byte, 1<<20)
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		for g := range strings.SplitSeq(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			if strings.Contains(g, "(*Importer).RecordStuckHold(") && strings.Contains(g, "(*writer).send(") &&
				strings.Contains(g, "TestRecordStuckHoldReadsSizeBeforeItsWrite") {
				return
			}
		}
	}
	t.Fatal("RecordStuckHold never asked to write")
}
