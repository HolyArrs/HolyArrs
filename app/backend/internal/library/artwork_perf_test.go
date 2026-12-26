package library

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArtworkPathPreservesStableModTimeAndSkipsFreshChtimes(t *testing.T) {
	dir := t.TempDir()
	c := &ArtworkCache{Dir: dir}

	// Stable file: ModTime must never change on Path(), keeping ServeArtwork ETag valid (304).
	stable := ArtworkName("https://example.test/stable/poster.jpg")
	sp := filepath.Join(dir, stable)
	if err := os.WriteFile(sp, []byte("img"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, checkName(stable)), []byte(`"v1"`), 0o640); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(sp, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	got, ok := c.Path(stable)
	if !ok {
		t.Fatal("Path missed stable file")
	}
	st, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if !st.ModTime().Equal(oldTime) {
		t.Fatalf("stable ModTime bumped: got %v, want %v", st.ModTime(), oldTime)
	}
	w1 := httptest.NewRecorder()
	ServeArtwork(w1, httptest.NewRequest(http.MethodGet, "/art/"+stable, nil), stable, got)
	etag := w1.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	got2, _ := c.Path(stable)
	w2 := httptest.NewRecorder()
	r2 := httptest.NewRequest(http.MethodGet, "/art/"+stable, nil)
	r2.Header.Set("If-None-Match", etag)
	ServeArtwork(w2, r2, stable, got2)
	if w2.Code != http.StatusNotModified {
		t.Fatalf("second request got %d, want 304 (ETag %s)", w2.Code, etag)
	}

	// Non-stable fresh file (<1h old): mtime untouched.
	fresh := ArtworkName("https://image.tmdb.org/t/p/w500/fresh.jpg")
	fp := filepath.Join(dir, fresh)
	if err := os.WriteFile(fp, []byte("img2"), 0o640); err != nil {
		t.Fatal(err)
	}
	recent := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	if err := os.Chtimes(fp, recent, recent); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Path(fresh); !ok {
		t.Fatal("Path missed fresh file")
	}
	stFresh, _ := os.Stat(fp)
	if !stFresh.ModTime().Equal(recent) {
		t.Fatalf("fresh non-stable ModTime bumped unnecessarily: got %v, want %v", stFresh.ModTime(), recent)
	}

	// Non-stable stale file (>1h old): mtime refreshed for LRU.
	stale := ArtworkName("https://image.tmdb.org/t/p/w500/stale.jpg")
	stp := filepath.Join(dir, stale)
	if err := os.WriteFile(stp, []byte("img3"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stp, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Path(stale); !ok {
		t.Fatal("Path missed stale file")
	}
	stStale, _ := os.Stat(stp)
	if !stStale.ModTime().After(oldTime.Add(time.Hour)) {
		t.Fatalf("stale non-stable ModTime was not refreshed: got %v", stStale.ModTime())
	}

	// Reject traversal, absolute paths, and symlinks escaping c.Dir.
	if _, ok := c.Path("../outside.jpg"); ok {
		t.Fatal("Path accepted parent traversal")
	}
	if _, ok := c.Path("/etc/passwd"); ok {
		t.Fatal("Path accepted absolute path")
	}
	outside := filepath.Join(t.TempDir(), "outside.jpg")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	escName := ArtworkName("https://image.tmdb.org/t/p/w500/escape.jpg")
	if err := os.Symlink(outside, filepath.Join(dir, escName)); err == nil {
		if _, ok := c.Path(escName); ok {
			t.Fatal("Path accepted symlink escaping cache dir")
		}
	}
}
