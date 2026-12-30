package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// ruddarrNotificationBody is a webhook record as Ruddarr creates it, with
// every supportsOn flag false in the stored body.
func ruddarrNotificationBody(id int64, address string) string {
	m := map[string]any{
		"name": "Ruddarr", "implementation": "Webhook", "implementationName": "Webhook", "configContract": "WebhookSettings",
		"onGrab": false, "onDownload": false, "onUpgrade": false, "onRename": false,
		"onSeriesAdd": false, "onSeriesDelete": false, "onEpisodeFileDelete": false, "onEpisodeFileDeleteForUpgrade": false,
		"onMovieAdded": false, "onMovieDelete": false, "onMovieFileDelete": false, "onMovieFileDeleteForUpgrade": false,
		"onHealthIssue": false, "onHealthRestored": false, "onApplicationUpdate": false, "onManualInteractionRequired": false,
		"onImportComplete": false,
		"supportsOnGrab":   false, "supportsOnDownload": false, "supportsOnUpgrade": false, "supportsOnRename": false,
		"supportsOnHealthIssue": false, "supportsOnHealthRestored": false, "supportsOnApplicationUpdate": false,
		"supportsOnManualInteractionRequired": false, "supportsOnImportComplete": false,
		"supportsOnSeriesAdd": false, "supportsOnSeriesDelete": false, "supportsOnEpisodeFileDelete": false,
		"supportsOnEpisodeFileDeleteForUpgrade": false, "supportsOnMovieAdded": false, "supportsOnMovieDelete": false,
		"supportsOnMovieFileDelete": false, "supportsOnMovieFileDeleteForUpgrade": false,
		"fields": []any{
			map[string]any{"name": "url", "value": address}, map[string]any{"name": "method", "value": "1"},
			map[string]any{"name": "username", "value": ""}, map[string]any{"name": "password", "value": ""},
		},
	}
	if id > 0 {
		m["id"] = id
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func supportsFlags(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if strings.HasPrefix(k, "supportsOn") {
			out[k] = v
		}
	}
	return out
}

func sameFlags(t *testing.T, where string, got, want map[string]any) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s flags %v, want %v", where, got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s %s = %v, want %v", where, k, got[k], v)
		}
	}
}

// Ruddarr's calls through the whole app: the extra file list, the task
// import list, deleting several episode files at once, and the hook
// record's supportsOn flags on add, list and change.
func TestOldAppRuddarrCalls(t *testing.T) {
	t.Parallel()
	f := newOldAppFix(t)
	f.turnOn()
	s, r := "/sonarr/api/v3/", "/radarr/api/v3/"

	// The Radarr Files section asks for /moviefile and /extrafile together.
	if st, b := f.pulsarr(f.radarrKey, "GET", r+"extrafile?movieId=1", ""); st != 200 || strings.TrimSpace(b) != "[]" {
		t.Fatalf("radarr extrafile: %d %s", st, b)
	}
	// The task import view asks both sides for files to import by hand.
	for _, side := range []struct{ key, path string }{
		{f.sonarrKey, s + "manualimport?downloadId=abc&filterExistingFiles=false"},
		{f.radarrKey, r + "manualimport?downloadId=abc&filterExistingFiles=false"},
	} {
		if st, b := f.pulsarr(side.key, "GET", side.path, ""); st != 200 || strings.TrimSpace(b) != "[]" {
			t.Fatalf("%s: %d %s", side.path, st, b)
		}
	}
	// The other side's key reaches neither new route.
	if st, _ := f.pulsarr(f.sonarrKey, "GET", r+"extrafile?movieId=1", ""); st != 401 && st != 403 {
		t.Fatalf("extrafile with the sonarr key: %d", st)
	}
	if st, _ := f.pulsarr(f.radarrKey, "GET", s+"manualimport?downloadId=abc", ""); st != 401 && st != 403 {
		t.Fatalf("manualimport with the radarr key: %d", st)
	}

	// Deleting several episode files in one call.
	show := f.addLabShow()
	slots := f.slotsOf(show)
	relOne := "Lab Show (2025)/Season 01/Lab Show - S01E01.mkv"
	relTwo := "Lab Show (2025)/Season 01/Lab Show - S01E02.mkv"
	for _, rel := range []string{relOne, relTwo} {
		full := filepath.Join(f.showDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	one := f.putFileAs(slots[[2]int{1, 1}], mediafiles.File{RelativePath: relOne, Size: 5 << 20, Quality: mediafiles.Quality{Resolution: 1080, Source: "web_dl"}})
	two := f.putFileAs(slots[[2]int{1, 2}], mediafiles.File{RelativePath: relTwo, Size: 5 << 20, Quality: mediafiles.Quality{Resolution: 1080, Source: "web_dl"}})
	body := fmt.Sprintf("{\"episodeFileIds\":[%d,%d]}", one, two)
	if st, b := f.pulsarr(f.sonarrKey, "DELETE", s+"episodefile/bulk", body); st != 409 || !strings.Contains(b, "Let these apps delete files") {
		t.Fatalf("bulk delete with the switch off: %d %s", st, b)
	}
	if st, b := f.session("PUT", "/api/v1/settings/old-app-api", "{\"delete_files\":true}"); st != 200 || !strings.Contains(b, "\"delete_files\":true") {
		t.Fatalf("turn on delete files: %d %s", st, b)
	}
	if st, b := f.pulsarr(f.sonarrKey, "DELETE", s+"episodefile/bulk", "{\"episodeFileIds\":[]}"); st != 400 || !strings.Contains(b, "EpisodeFileIds") {
		t.Fatalf("empty bulk delete: %d %s", st, b)
	}
	if st, b := f.pulsarr(f.sonarrKey, "DELETE", s+"episodefile/bulk", "{\"episodeFileIds\":[999999]}"); st != 404 {
		t.Fatalf("unknown bulk delete id: %d %s", st, b)
	}
	if st, b := f.pulsarr(f.sonarrKey, "DELETE", s+"episodefile/bulk", body); st != 200 || strings.TrimSpace(b) != "{}" {
		t.Fatalf("bulk delete: %d %s", st, b)
	}
	for _, rel := range []string{relOne, relTwo} {
		if _, err := os.Stat(filepath.Join(f.showDir, rel)); !os.IsNotExist(err) {
			t.Fatalf("%s is still in place", rel)
		}
	}
	held, _ := filepath.Glob(filepath.Join(f.showDir, importer.HoldingDir, "*", "Lab Show (2025)", "Season 01", "*.mkv"))
	if len(held) != 2 {
		t.Fatalf("%d files in the holding folder, want 2", len(held))
	}
	files := arrList(t, "episode files", f.arrOK(f.sonarrKey, "GET", s+"episodefile?seriesId="+arrItoa(show), "", 200), 0)
	if len(files) != 0 {
		t.Fatalf("episode files after the bulk delete: %v", files)
	}
	if st, _ := f.pulsarr(f.sonarrKey, "GET", s+"series/"+arrItoa(show), ""); st != 200 {
		t.Fatalf("the show went: %d", st)
	}

	// Ruddarr's own webhook reads its supportsOn flags from the records.
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(hookSrv.Close)
	for _, side := range []struct {
		name, key, prefix string
		shows, movies     bool
	}{
		{"sonarr", f.sonarrKey, s, true, false},
		{"radarr", f.radarrKey, r, false, true},
	} {
		st, b := f.pulsarr(side.key, "GET", side.prefix+"notification/schema", "")
		var kinds []map[string]any
		if st != 200 || json.Unmarshal([]byte(b), &kinds) != nil || len(kinds) != 1 {
			t.Fatalf("%s schema: %d %s", side.name, st, b)
		}
		want := supportsFlags(kinds[0])
		address := hookSrv.URL + "/" + side.name
		st, b = f.pulsarr(side.key, "POST", side.prefix+"notification", ruddarrNotificationBody(0, address))
		var added map[string]any
		if st != 201 || json.Unmarshal([]byte(b), &added) != nil {
			t.Fatalf("%s add hook: %d %s", side.name, st, b)
		}
		got := supportsFlags(added)
		sameFlags(t, side.name+" add", got, want)
		for _, k := range []string{"supportsOnGrab", "supportsOnDownload", "supportsOnUpgrade", "supportsOnManualInteractionRequired"} {
			if got[k] != true {
				t.Errorf("%s add %s = %v, want true", side.name, k, got[k])
			}
		}
		if got["supportsOnApplicationUpdate"] != false {
			t.Errorf("%s add supportsOnApplicationUpdate = %v, want false", side.name, got["supportsOnApplicationUpdate"])
		}
		if side.shows {
			if got["supportsOnSeriesAdd"] != true || got["supportsOnSeriesDelete"] != true || got["supportsOnEpisodeFileDelete"] != true || got["supportsOnEpisodeFileDeleteForUpgrade"] != true || got["supportsOnImportComplete"] != false {
				t.Errorf("sonarr show flags: %v", got)
			}
		}
		if side.movies {
			if got["supportsOnMovieAdded"] != true || got["supportsOnMovieDelete"] != true || got["supportsOnMovieFileDelete"] != true || got["supportsOnMovieFileDeleteForUpgrade"] != true {
				t.Errorf("radarr movie flags: %v", got)
			}
		}
		st, b = f.pulsarr(side.key, "GET", side.prefix+"notification", "")
		var list []map[string]any
		if st != 200 || json.Unmarshal([]byte(b), &list) != nil || len(list) != 1 {
			t.Fatalf("%s list hooks: %d %s", side.name, st, b)
		}
		sameFlags(t, side.name+" list", supportsFlags(list[0]), want)
		id := num(added["id"])
		st, b = f.pulsarr(side.key, "PUT", side.prefix+"notification/"+arrItoa(id), ruddarrNotificationBody(id, address))
		var changed map[string]any
		if st != 202 || json.Unmarshal([]byte(b), &changed) != nil {
			t.Fatalf("%s change hook: %d %s", side.name, st, b)
		}
		sameFlags(t, side.name+" change", supportsFlags(changed), want)
	}
}
