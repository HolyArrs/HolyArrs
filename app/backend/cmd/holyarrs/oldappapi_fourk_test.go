package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The 4K addresses share their side's switch and key, and a browser link
// opened from an app's 4K server reaches the title page.
func TestOldAppFourKAddresses(t *testing.T) {
	t.Parallel()
	f := newOldAppFix(t, "/holyarrs")
	if st, _, _ := f.arr("whatever", "GET", "/radarr4k/api/v3/system/status", ""); st != 404 {
		t.Fatalf("off: %d", st)
	}
	f.turnOn()
	for path, c := range map[string]struct {
		key  string
		want int
	}{
		"/radarr4k/api/v3/system/status": {f.radarrKey, 200}, "/sonarr4k/api/v3/system/status": {f.sonarrKey, 200},
		"/radarr4k/api/v3/movie": {f.sonarrKey, 401}, "/sonarr4k/api/v3/series": {f.radarrKey, 401}, "/radarr4k/api/v3/tag": {"", 401},
	} {
		if st, _, b := f.arr(c.key, "GET", path, ""); st != c.want {
			t.Errorf("%s: %d, want %d: %s", path, st, c.want, b)
		}
	}
	if m := f.arrOK(f.radarrKey, "GET", "/radarr4k/api/v3/system/status", "", 200).(map[string]any); m["urlBase"] != "/holyarrs/radarr4k" || m["appName"] != "Radarr" {
		t.Errorf("status: %v", m)
	}

	// A movie with no 4K copy: on /radarr, not on /radarr4k, and safe from it.
	st, _, b := f.arr(f.radarrKey, "POST", "/radarr/api/v3/movie", fmt.Sprintf(`{"tmdbId":693134,"rootFolderPath":%q,"monitored":true}`, f.movieDir))
	if st != 201 {
		t.Fatalf("add: %d %s", st, b)
	}
	if l := f.arrOK(f.radarrKey, "GET", "/radarr4k/api/v3/movie", "", 200).([]any); len(l) != 0 {
		t.Errorf("4K list: %v", l)
	}
	if st, _, _ := f.arr(f.radarrKey, "DELETE", "/radarr4k/api/v3/movie/1", ""); st != 405 {
		t.Errorf("delete on 4K: %d", st)
	}
	// The client follows redirects, as many apps do: none may lead to /radarr.
	for _, p := range []string{"/radarr4k//api/v3/movie/1", "/radarr4k/api/v3//movie/1", "/radarr4k/%2e/api/v3/movie/1", "/radarr4k/api%2F%2Fv3/movie/1", "/radarr4k/x/../api/v3/movie/1", "//radarr4k/api/v3/movie/1"} {
		for _, method := range []string{"DELETE", "PUT", "GET"} {
			if st, _, b := f.arr(f.radarrKey, method, p, `{"id":1,"monitored":false}`); st < 400 && !strings.HasPrefix(b, "<!doctype html>") {
				t.Errorf("%s %s: %d %s", method, p, st, b)
			}
		}
	}
	if m := f.arrOK(f.radarrKey, "GET", "/radarr/api/v3/movie/1", "", 200).(map[string]any); m["monitored"] != true {
		t.Errorf("the movie after those calls: %v", m)
	}

	// Marked as the 4K copy, it is there, with its pictures under the 4K address.
	if err := f.s.Write(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE titles SET backdrop = 'https://img.example/w.jpg'"); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE versions SET four_k = 1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if st, _, b := f.arr(f.radarrKey, "GET", "/radarr4k/api/v3/movie", ""); st != 200 || !strings.Contains(b, "/holyarrs/radarr4k/MediaCover/") {
		t.Errorf("4K list: %d %s", st, b)
	}
	if st, hd, b := f.arr(f.radarrKey, "POST", "/radarr4k/api/v3/command", `{"name":"RescanMovie","movieId":1}`); st != 201 || !strings.HasPrefix(hd.Get("Location"), "/holyarrs/radarr4k/api/v3/command/") {
		t.Errorf("rescan: %d %q %s", st, hd.Get("Location"), b)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if st, hd, _ := f.call(noFollow, "", "GET", "/radarr4k/movie/7", ""); st != 302 || hd.Get("Location") != "/holyarrs/title/movie/7" {
		t.Errorf("link: %d %q", st, hd.Get("Location"))
	}
}
