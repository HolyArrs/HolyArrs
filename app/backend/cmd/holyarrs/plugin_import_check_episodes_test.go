package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
)

// TestCheckFilesCarryTheirEpisodes: a plugin reads the episodes of a show's
// file, a special's season 0 included. A file without any has no such field,
// and one outside the plugin's folders is not named at all.
func TestCheckFilesCarryTheirEpisodes(t *testing.T) {
	root := t.TempDir()
	path := func(name string) string { return filepath.Join(root, name) }
	for _, name := range []string{"double.mkv", "special.mkv", "movie.mkv", "outside.mkv"} {
		if err := os.WriteFile(path(name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folderOf := func(file string) (string, string, bool) {
		return "downloads", filepath.Base(file), filepath.Base(file) != "outside.mkv"
	}
	files := checkFiles(folderOf, []string{path("double.mkv"), path("special.mkv"), path("movie.mkv"), path("outside.mkv")}, map[string][]importer.CheckEpisode{
		path("double.mkv"):  {{Season: 1, Episode: 1}, {Season: 1, Episode: 2}},
		path("special.mkv"): {{Season: 0, Episode: 4}},
		path("outside.mkv"): {{Season: 1, Episode: 3}},
	})
	got, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"folder":"downloads","path":"double.mkv","episodes":[{"season":1,"episode":1},{"season":1,"episode":2}]},` +
		`{"folder":"downloads","path":"special.mkv","episodes":[{"season":0,"episode":4}]},{"folder":"downloads","path":"movie.mkv"}]`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if none := checkFiles(nil, []string{path("double.mkv")}, nil); none == nil || len(none) != 0 {
		t.Fatalf("no folder granted: %v", none)
	}
}
