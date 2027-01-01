package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Import by hand offers a books folder only while the books switch is on.
func TestByHandPlacesLeaveOutHiddenBooks(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	films, books := t.TempDir(), t.TempDir()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		for path, kind := range map[string]string{films: "movie", books: "book"} {
			if _, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{Path: path, Kind: kind, Label: kind, Health: "ok", SameDiskAs: []int64{}}, domain.System); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	im := &Importer{Store: s}
	for flags, want := range map[string]bool{"books": true, "": false} {
		t.Setenv("HOLYARRS_FLAGS", flags)
		ps, err := im.ByHandPlaces(ctx)
		if err != nil || !ps.Holds(filepath.Join(films, "a.mkv")) || ps.Holds(filepath.Join(books, "a.epub")) != want {
			t.Fatalf("switch %q: %+v %v", flags, ps, err)
		}
	}
}
