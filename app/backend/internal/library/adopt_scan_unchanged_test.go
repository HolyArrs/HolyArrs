package library

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestVideoFactsUnchanged(t *testing.T) {
	p := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(p, []byte("abcdef"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	info := map[string]any{
		"inspection_size":     fi.Size(),
		"inspection_modified": strconv.FormatInt(fi.ModTime().UnixNano(), 10),
	}
	if !videoFactsUnchanged(info, fi) {
		t.Fatal("expected matching size and mtime to be unchanged")
	}
	info["inspection_size"] = fi.Size() + 1
	if videoFactsUnchanged(info, fi) {
		t.Fatal("expected different size to be treated as changed")
	}
	info["inspection_size"] = fi.Size()
	info["inspection_modified"] = "0"
	if videoFactsUnchanged(info, fi) {
		t.Fatal("expected different mtime to be treated as changed")
	}
}
