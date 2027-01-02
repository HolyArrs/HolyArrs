package migrate

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A move from another app names a books folder only while the books switch is on.
func TestMoveLeavesOutHiddenBooksFolder(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{Path: "/books", Kind: "book", Label: "Books", Health: "ok", SameDiskAs: []int64{}}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for flags, want := range map[string]int{"books": 1, "": 0} {
		t.Setenv("HOLYARRS_FLAGS", flags)
		if paths, folders := libraryFolderPaths(ctx, st), libraryFolders(ctx, st); len(paths) != want || len(folders) != want {
			t.Fatalf("switch %q: %v %v", flags, paths, folders)
		}
	}
}
