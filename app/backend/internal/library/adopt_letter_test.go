package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLetterFoldersAreLookedInside(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		want  string
	}{
		{"one movie folder, no year", []string{"A/Alien/alien.mkv"}, "A/Alien"},
		{"no year, video one level deeper", []string{"B/Big Movie/Disc 1/a.mkv", "B/Big Movie/Disc 2/b.mkv"}, "B/Big Movie"},
		{"digit folder", []string{"0/2001 A Space Odyssey/a.mkv"}, "0/2001 A Space Odyssey"},
		{"hash folder", []string{"#/Se7en/a.mkv"}, "#/Se7en"},
		{"one loose movie file", []string{"C/Cars (2006).mkv"}, ""},
		{"one-letter movie keeps its year", []string{"M (1931)/m.mkv"}, "M (1931)"},
		{"one-letter movie with only extras is not a group", []string{"M/m.mkv", "M/Extras/x.mkv"}, "M"},
		{"normal movie folder", []string{"Heat (1995)/heat.mkv"}, "Heat (1995)"},
		{"two-letter folder is a movie", []string{"AB/ab.mkv"}, "AB"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			for _, f := range c.files {
				p := filepath.Join(root, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ents, _ := os.ReadDir(root)
			got := strings.Join(movieFolders(root, ents), ",")
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
