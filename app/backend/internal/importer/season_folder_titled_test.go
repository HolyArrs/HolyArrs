package importer

import (
	"os"
	"path/filepath"
	"testing"
)

// #1320: a season folder carrying the show's name is reused after the
// pattern or the title changes.
func TestExistingTitledSeasonFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Breaking Bad (2008)")
	for _, n := range []string{"Breaking Bad Season 01", "Breaking Bad Season 12", "Other Season 2"} {
		if err := os.MkdirAll(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		season      int
		named, want string
	}{
		{1, "Season 1", "Breaking Bad Season 01"},
		{1, "Renamed Show Season 01", "Breaking Bad Season 01"},
		{2, "Season 2", "Season 2"},
	} {
		if got := ExistingSeasonFolder(dir, c.season, c.named); got != c.want {
			t.Errorf("season %d %q: got %q, want %q", c.season, c.named, got, c.want)
		}
	}
}
