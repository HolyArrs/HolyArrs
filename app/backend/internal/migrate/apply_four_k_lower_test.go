package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMoveFourKCopyNeverTakesALowerFile: both Radarrs called their folder
// the same, so the 4K app's place here is a 1080p folder that does not
// hold the file it recorded; the lone 1080p cut there is not its 4K copy.
func TestMoveFourKCopyNeverTakesALowerFile(t *testing.T) {
	l, fourKFile, _ := fourKLab(t, false)
	if err := os.Remove(fourKFile); err != nil {
		t.Fatal(err)
	}
	writeVideo(t, filepath.Join(filepath.Dir(fourKFile), "The.Matrix.1999.EXTENDED.1080p.BluRay.REMUX.mkv"), "a 1080p cut")
	mv := l.move(t, Choices{})
	if mv.Report == nil {
		t.Fatalf("move %+v", mv)
	}
	line := lineOf(t, mv.Report, "title:movie:tmdb:603")
	if got := versionFiles(t, l, true); len(got) != 0 {
		t.Fatalf("the 4K Version took %v: %+v", got, line)
	}
	var n int
	if err := l.st.Read().QueryRow("SELECT count(*) FROM versions WHERE four_k = 1").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 || !strings.Contains(line.Detail, "its 4K copy was not brought") || !strings.Contains(line.Detail, "1080p") {
		t.Fatalf("%d 4K Versions; line %+v", n, line)
	}
}

// TestMoveFourKFallbackTakesAnUnmarkedFile: a 4K file renamed since the
// read, with no resolution in its name, still comes over.
func TestMoveFourKFallbackTakesAnUnmarkedFile(t *testing.T) {
	l, fourKFile, _ := fourKLab(t, false)
	if err := os.Rename(fourKFile, filepath.Join(filepath.Dir(fourKFile), "The Matrix.mkv")); err != nil {
		t.Fatal(err)
	}
	if mv := l.move(t, Choices{}); mv.Report == nil {
		t.Fatalf("move %+v", mv)
	}
	if got := versionFiles(t, l, true); len(got) != 1 || got[0] != "The Matrix (1999)/The Matrix.mkv" {
		t.Fatalf("the 4K Version took %v", got)
	}
}
