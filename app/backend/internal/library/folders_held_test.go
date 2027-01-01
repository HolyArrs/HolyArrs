package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

func TestDeleteFolderRespectsCanceledLockFiles(t *testing.T) {
	s := open(t)
	lf := addFolder(t, s)
	unlock := s.LockFiles()
	defer unlock()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := DeleteFolder(ctx, s, lf.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestDeleteFolderHeldOnDiskOutsideWrite(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	id, err := AddMovie(ctx, s, dune, AddOptions{}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	v := versionsOf(t, s, id)[0]
	rel := importer.HoldingDir + "/held.mkv"
	outside := filepath.Join(t.TempDir(), "outside.mkv")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	heldDir := filepath.Join(lf.Path, importer.HoldingDir)
	if err := os.MkdirAll(heldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	heldPath := filepath.Join(lf.Path, filepath.FromSlash(rel))
	if err := os.WriteFile(heldPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO files (version_id, relative_path, size, state, role, origin, placed_by, added_at, created_at, updated_at, created_by, updated_by)
			VALUES (?, ?, 1, 'gone', 'main', 'found', 'move', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', '{}', '{}')`, v.ID, rel)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Active title takes precedence over held files.
	if err := DeleteFolder(ctx, s, lf.ID); !errors.Is(err, ErrFolderInUse) {
		t.Fatalf("expected ErrFolderInUse precedence, got %v", err)
	}

	// Remove the title so held file check runs.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET state = 'removed' WHERE id = ?", id)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Regular held file blocks deletion.
	if err := DeleteFolder(ctx, s, lf.ID); !errors.Is(err, ErrFolderHeld) {
		t.Fatalf("expected ErrFolderHeld for regular file, got %v", err)
	}

	// Symlink held file pointing outside root also blocks deletion.
	if err := os.Remove(heldPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, heldPath); err != nil {
		t.Fatal(err)
	}
	if err := DeleteFolder(ctx, s, lf.ID); !errors.Is(err, ErrFolderHeld) {
		t.Fatalf("expected ErrFolderHeld for symlink, got %v", err)
	}

	// Missing held file allows deletion.
	if err := os.Remove(heldPath); err != nil {
		t.Fatal(err)
	}
	if err := DeleteFolder(ctx, s, lf.ID); err != nil {
		t.Fatalf("expected delete to succeed once held file is gone, got %v", err)
	}
}
