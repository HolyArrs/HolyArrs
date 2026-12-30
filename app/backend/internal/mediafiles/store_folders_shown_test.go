package mediafiles

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// The tags of a books folder are offered only while the folder is shown.
func TestFolderTagsWithoutHiddenBooks(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		for kind, tag := range map[string]string{"movie": "anime", "book": "calibre"} {
			if _, err := database.Insert(tx, "library_folders", &LibraryFolder{Path: "/" + kind, Kind: kind, Label: kind, Health: "ok", SameDiskAs: []int64{}, NewTitleTags: []string{tag}}, domain.System); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for flags, books := range map[string]int{"books": 1, "": 0} {
		t.Setenv("HOLYARRS_FLAGS", flags)
		if got, err := FolderTagUses(ctx, s.Read()); err != nil || got["anime"] != 1 || got["calibre"] != books {
			t.Fatalf("switch %q: %v %v", flags, got, err)
		}
	}
}
