package downloads

import (
	"encoding/json"
	"testing"
)

// A client shared with Sonarr and Radarr (#3350): with own_only on, the
// categories named after them are not taken, or their torrents would count as
// HolyArrs's own. Without it they are picked, as someone who moves over wants.
func TestOwnOnlyLeavesOtherAppsCategories(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		ownOnly       bool
		movies, shows string
	}{{true, "", ""}, {false, "radarr", "Sonarr"}} {
		srv, _ := dlServer(t)
		fake, u := startFake(t)
		fake.listCats, fake.cats = true, []string{"Sonarr", "radarr", "music"}
		var d DownloaderView
		_ = json.Unmarshal(do(t, "POST", srv.URL+"/api/v1/downloaders", body(map[string]any{"name": "Shared", "kind": "qbittorrent", "url": u,
			"category": "holyarrs", "own_only": c.ownOnly, "allow_local_network": true}), 201), &d)
		if d.Category != "holyarrs" || d.CategoryMovies != c.movies || d.CategoryShows != c.shows || d.CategoryMusic != "music" {
			t.Fatalf("own_only %v: %+v", c.ownOnly, d)
		}
		var out struct {
			Listed bool              `json:"listed"`
			Picks  map[string]string `json:"picks"`
		}
		_ = json.Unmarshal(do(t, "GET", srv.URL+"/api/v1/downloaders/"+itoa(d.ID)+"/categories", "", 200), &out)
		if !out.Listed || out.Picks["movie"] != c.movies || out.Picks["show"] != c.shows {
			t.Fatalf("own_only %v: list %+v", c.ownOnly, out)
		}
	}
}
