package importer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
)

// A book that is a link counts only when the person has links followed.
func TestReadBookFolderFollowsLinksOnlyWhenAsked(t *testing.T) {
	outside, dir := t.TempDir(), t.TempDir()
	if err := bookfiles.Write(outside, []bookfiles.File{{Path: "a.epub", Data: bookfiles.Make("epub", bookfiles.SaltLantern)}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "a.epub"), filepath.Join(dir, "a.epub")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	was := FollowLinks
	t.Cleanup(func() { FollowLinks = was })
	for _, follow := range []bool{false, true} {
		FollowLinks = follow
		f, err := ReadBookFolder(context.Background(), dir)
		if err != nil || (len(f.Books) == 1) != follow {
			t.Errorf("follow %v: %d books, %v", follow, len(f.Books), err)
		}
		if cover, err := ReadBookCover(filepath.Join(dir, "a.epub")); (err == nil && len(cover) > 0) != follow {
			t.Errorf("follow %v: a cover of %d bytes, %v", follow, len(cover), err)
		}
	}
}
