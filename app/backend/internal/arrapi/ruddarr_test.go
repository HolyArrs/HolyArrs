package arrapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// Ruddarr asks for Radarr's extra file list beside /moviefile. HolyArrs
// keeps no extra files, so the answer is an empty list.
func TestRuddarrExtraFiles(t *testing.T) {
	h := newHookRig(t)
	st, body := h.do("radarr", "GET", "extrafile?movieId=1", "")
	if st != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("radarr extrafile: %d %s", st, body)
	}
	if st, _ := h.do("sonarr", "GET", "extrafile?movieId=1", ""); st != 404 {
		t.Fatalf("sonarr extrafile: %d", st)
	}
}

// Ruddarr's task import view asks both sides for files to import by hand.
// HolyArrs imports finished downloads itself, so there are none.
func TestRuddarrManualImportEmpty(t *testing.T) {
	h := newHookRig(t)
	for _, side := range []string{"sonarr", "radarr"} {
		for _, path := range []string{"manualimport?downloadId=abc&filterExistingFiles=false", "manualimport"} {
			st, body := h.do(side, "GET", path, "")
			if st != 200 || strings.TrimSpace(body) != "[]" {
				t.Fatalf("%s %s: %d %s", side, path, st, body)
			}
		}
	}
}

// bulkCall sends a request with a body to a fileRig's side.
func bulkCall(r *fileRig, side, method, path, body string) (int, string) {
	srv := r.son
	if side == "radarr" {
		srv = r.rad
	}
	req := httptest.NewRequest(method, "/"+side+"/api/v3/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(webserver.ContextWith(req.Context(), r.caller))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// Ruddarr deletes several episode files in one call. Each file takes the
// single delete's path: the switch is needed, unknown ids answer 404, and
// each file goes to the holding folder with the show left in place.
func TestDeleteEpisodeFilesBulk(t *testing.T) {
	r := newFileRig(t)
	one := r.file(r.lib.mainVer, "Lab Show/Season 1/Lab Show - S01E01.mkv", r.lib.slots["e1"])
	two := r.file(r.lib.mainVer, "Lab Show/Season 1/Lab Show - S01E02-E03.mkv", r.lib.slots["e2"], r.lib.slots["e3"])
	both := `{"episodeFileIds":[` + itoa(one) + `,` + itoa(two) + `]}`

	if st, b := bulkCall(r, "sonarr", "DELETE", "episodefile/bulk", `{"episodeFileIds":[]}`); st != 400 || !strings.Contains(b, "EpisodeFileIds") {
		t.Fatalf("empty ids: %d %s", st, b)
	}
	if st, _ := bulkCall(r, "sonarr", "DELETE", "episodefile/bulk", `{"episodeFileIds":`); st != 400 {
		t.Fatalf("broken JSON: %d", st)
	}
	if st, b := bulkCall(r, "sonarr", "DELETE", "episodefile/bulk", `{"episodeFileIds":[999999]}`); st != 404 {
		t.Fatalf("unknown id: %d %s", st, b)
	}
	if st, b := bulkCall(r, "sonarr", "DELETE", "episodefile/bulk", both); st != 409 || !strings.Contains(b, "Let these apps delete files") {
		t.Fatalf("switch off: %d %s", st, b)
	}
	if !r.onDisk(r.lib.mainVer, "Lab Show/Season 1/Lab Show - S01E01.mkv") || !r.onDisk(r.lib.mainVer, "Lab Show/Season 1/Lab Show - S01E02-E03.mkv") {
		t.Fatal("a file went with the switch off")
	}

	r.on = true
	if st, b := bulkCall(r, "sonarr", "DELETE", "episodefile/bulk", both); st != 200 || strings.TrimSpace(b) != "{}" {
		t.Fatalf("bulk delete: %d %s", st, b)
	}
	for _, rel := range []string{"Lab Show/Season 1/Lab Show - S01E01.mkv", "Lab Show/Season 1/Lab Show - S01E02-E03.mkv"} {
		if r.onDisk(r.lib.mainVer, rel) {
			t.Fatalf("%s is still in place", rel)
		}
	}
	for _, s := range []string{"e1", "e2", "e3"} {
		if state, file := r.slotFile(r.lib.slots[s]); state != "wanted" || file.Valid {
			t.Fatalf("%s: %s %v", s, state, file)
		}
	}
	if st, _ := r.call("sonarr", "GET", "series/"+itoa(r.lib.show)); st != 200 {
		t.Fatalf("the show went: %d", st)
	}
	if st, _ := bulkCall(r, "sonarr", "DELETE", "episodefile/bulk", both); st != 404 {
		t.Fatalf("again: %d", st)
	}
	// A repeated id is deleted once.
	three := r.file(r.lib.mainVer, "Lab Show/Season 1/Lab Show - S01E01.mkv", r.lib.slots["e1"])
	dup := `{"episodeFileIds":[` + itoa(three) + `,` + itoa(three) + `]}`
	if st, b := bulkCall(r, "sonarr", "DELETE", "episodefile/bulk", dup); st != 200 || strings.TrimSpace(b) != "{}" {
		t.Fatalf("repeated id: %d %s", st, b)
	}
	if r.onDisk(r.lib.mainVer, "Lab Show/Season 1/Lab Show - S01E01.mkv") {
		t.Fatal("the repeated file is still in place")
	}
}

func hookFlags(t *testing.T, side string, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s record is not an object: %v", side, v)
	}
	flags := map[string]any{}
	for k, val := range m {
		if strings.HasPrefix(k, "supportsOn") {
			flags[k] = val
		}
	}
	return flags
}

// ruddarrHookBody is a webhook record as Ruddarr creates it: all its
// event switches and supportsOn flags are false in the stored body.
func ruddarrHookBody(id int64, name, address string) string {
	m := map[string]any{
		"name": name, "implementation": "Webhook", "implementationName": "Webhook", "configContract": "WebhookSettings",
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
			map[string]any{"name": "url", "value": address}, map[string]any{"name": "method", "value": 1},
			map[string]any{"name": "username", "value": ""}, map[string]any{"name": "password", "value": ""},
		},
	}
	if id > 0 {
		m["id"] = id
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// A hook record carries the same supportsOn flags as the schema of its
// side, on the list and on the add and change answers, so Ruddarr turns
// its event switches on.
func TestHooks_RecordSupportsFlags(t *testing.T) {
	h := newHookRig(t)
	rc := newReceiver(t)
	for _, side := range []string{"sonarr", "radarr"} {
		st, b := h.do(side, "GET", "notification/schema", "")
		var kinds []map[string]any
		if st != 200 || json.Unmarshal([]byte(b), &kinds) != nil || len(kinds) != 1 {
			t.Fatalf("%s schema: %d %s", side, st, b)
		}
		want := map[string]any{}
		for k, v := range kinds[0] {
			if strings.HasPrefix(k, "supportsOn") {
				want[k] = v
			}
		}
		address := rc.srv.URL + "/" + side
		st, b = h.do(side, "POST", "notification", ruddarrHookBody(0, "Ruddarr", address))
		var added map[string]any
		if st != 201 || json.Unmarshal([]byte(b), &added) != nil {
			t.Fatalf("%s add: %d %s", side, st, b)
		}
		got := hookFlags(t, side, added)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s add %s = %v, want %v", side, k, got[k], v)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s add flags %v, want %v", side, got, want)
		}
		for _, k := range []string{"supportsOnGrab", "supportsOnDownload", "supportsOnUpgrade", "supportsOnManualInteractionRequired", "supportsOnRename", "supportsOnHealthIssue", "supportsOnHealthRestored"} {
			if got[k] != true {
				t.Errorf("%s add %s = %v, want true", side, k, got[k])
			}
		}
		if got["supportsOnApplicationUpdate"] != false {
			t.Errorf("%s add supportsOnApplicationUpdate = %v, want false", side, got["supportsOnApplicationUpdate"])
		}
		if side == "sonarr" && got["supportsOnImportComplete"] != false {
			t.Errorf("sonarr add supportsOnImportComplete = %v, want false", got["supportsOnImportComplete"])
		}
		if side == "sonarr" {
			if got["supportsOnSeriesAdd"] != true || got["supportsOnSeriesDelete"] != true || got["supportsOnEpisodeFileDelete"] != true || got["supportsOnEpisodeFileDeleteForUpgrade"] != true {
				t.Errorf("sonarr show flags: %v", got)
			}
			if _, ok := got["supportsOnMovieAdded"]; ok {
				t.Errorf("sonarr record has Radarr flags: %v", got)
			}
		} else {
			if got["supportsOnMovieAdded"] != true || got["supportsOnMovieDelete"] != true || got["supportsOnMovieFileDelete"] != true || got["supportsOnMovieFileDeleteForUpgrade"] != true {
				t.Errorf("radarr movie flags: %v", got)
			}
			if _, ok := got["supportsOnSeriesAdd"]; ok {
				t.Errorf("radarr record has Sonarr flags: %v", got)
			}
		}

		st, b = h.do(side, "GET", "notification", "")
		var list []map[string]any
		if st != 200 || json.Unmarshal([]byte(b), &list) != nil || len(list) != 1 {
			t.Fatalf("%s list: %d %s", side, st, b)
		}
		got = hookFlags(t, side, list[0])
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s list %s = %v, want %v", side, k, got[k], v)
			}
		}
		id := int64(added["id"].(float64))
		st, b = h.do(side, "PUT", "notification/"+itoa(id), ruddarrHookBody(id, "Ruddarr", address))
		var changed map[string]any
		if st != 202 || json.Unmarshal([]byte(b), &changed) != nil {
			t.Fatalf("%s change: %d %s", side, st, b)
		}
		got = hookFlags(t, side, changed)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s change %s = %v, want %v", side, k, got[k], v)
			}
		}
	}
}
