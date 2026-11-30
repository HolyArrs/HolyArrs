package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScansSkipAppleDouble(t *testing.T) {
	lib := t.TempDir()
	d := filepath.Join(lib, "Band", "Album")
	_ = os.MkdirAll(d, 0o755)
	for _, n := range []string{"01 a.flac", "._01 a.flac", "ep.mkv", "._ep.mkv"} {
		_ = os.WriteFile(filepath.Join(d, n), []byte("x"), 0o644)
	}
	if got := listAudio(lib, "Band", 100); len(got) != 1 {
		t.Fatalf("audio: want 1, got %v", got)
	}
	if got := listVideos(lib, "Band"); len(got) != 1 {
		t.Fatalf("video: want 1, got %v", got)
	}
}
