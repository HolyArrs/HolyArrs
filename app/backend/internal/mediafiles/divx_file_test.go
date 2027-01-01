package mediafiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A .divx file is one video: it is not read as a show's whole pack, and a
// trailer put there by hand counts. "DivX" stays the codec of a release name.
func TestDivxFileIsAVideo(t *testing.T) {
	lib := []TitleRef{{ID: 1, Name: "Dungeon People", Year: 2024, Kind: "show"}}
	for name, pack := range map[string]bool{"[G] Dungeon People [1080p].divx": false, "[G] Dungeon People (Complete) DVDRip.DivX": true} {
		p := ParseForLibrary(name, releasename.Hints{Show: true}, lib)
		if (p.Kind.Value == releasename.KindComplete) != pack {
			t.Errorf("%s: kind %q", name, p.Kind.Value)
		}
	}
	dir := t.TempDir()
	own := filepath.Join(dir, "Heat (1995)-trailer.divx")
	if err := os.WriteFile(own, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findTrailer(trailerTitle{Folder: dir, Video: filepath.Join(dir, "Heat (1995).mkv")}); got != own {
		t.Errorf("trailer %q", got)
	}
}
