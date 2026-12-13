package library

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A rescan holds the file lock while it works; saving or adding a Version
// touches no file and must not wait for it (#1982).
func TestVersionSavesDoNotWaitForTheFileLock(t *testing.T) {
	dir := t.TempDir()
	s, err := database.Open(filepath.Join(dir, "db"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	seedMoviesForRescanLockTest(t, s, filepath.Join(dir, "movies"), 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var title, version int64
	if err := s.Read().QueryRowContext(ctx, "SELECT title_id, id FROM versions LIMIT 1").Scan(&title, &version); err != nil {
		t.Fatal(err)
	}
	defer s.LockFiles()()

	by := domain.Actor{Kind: "system"}
	keep := false
	if _, err := EditVersion(ctx, s, title, version, VersionChange{KeepUpToDate: &keep}, by); err != nil {
		t.Errorf("edit: %v", err)
	}
	if _, err := AddVersion(ctx, s, title, VersionInput{Label: "4K"}, nil, time.Now(), by); err != nil {
		t.Errorf("add: %v", err)
	}
}
