package importer

import (
	"os"
	"path/filepath"
	"testing"
)

// #1615: a ".ts" ending on a Matroska or MP4 file takes the real extension.
func TestLibraryExt1615(t *testing.T) {
	dir := t.TempDir()
	mkv := []byte("\x1a\x45\xdf\xa3\x01\x00\x00\x00")
	mp4 := []byte("\x00\x00\x00\x18ftypisom")
	ts := []byte("\x47\x40\x00\x10\x00\x00\x00\x00")
	cases := []struct {
		name      string
		head      []byte
		base, ext string
	}{
		{"The.Animatrix.2003.mkv.ts", mkv, "The.Animatrix.2003", ".mkv"},
		{"The.Animatrix.2003.ts", mkv, "The.Animatrix.2003", ".mkv"},
		{"The.Animatrix.2003.mkv.m2ts", mp4, "The.Animatrix.2003.mkv", ".mp4"},
		{"Real.Stream.ts", ts, "Real.Stream", ".ts"},
		{"Plain.mkv", ts, "Plain", ".mkv"},
	}
	for _, c := range cases {
		p := filepath.Join(dir, c.name)
		if err := os.WriteFile(p, c.head, 0o644); err != nil {
			t.Fatal(err)
		}
		if base, ext := libraryExt(p); base != c.base || ext != c.ext {
			t.Errorf("%s: got %q %q, want %q %q", c.name, base, ext, c.base, c.ext)
		}
	}
}
