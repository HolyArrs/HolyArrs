package importer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRealPathFollowsLinksAboveAMissingPath(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(data, link); err != nil {
		t.Skip("symlinks unavailable here:", err)
	}
	missing := filepath.Join(link, "imports", "a.mkv")
	if got, want := realPath(missing), filepath.Join(data, "imports", "a.mkv"); got != want {
		t.Errorf("realPath(%s) = %s, want %s", missing, got, want)
	}
	if !UnsafeFolder(filepath.Join(link, "imports"), data) {
		t.Error("a missing folder inside the data folder, through a link, was not refused")
	}
	if !insideFolders(missing, []string{data}) {
		t.Error("a missing file inside the granted folder, through a link, was not inside")
	}
}
