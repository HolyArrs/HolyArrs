package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/sites/fakesite"
)

// Another app's subtitle over the API: refused until the owner allows it, for a
// person and for a plugin that may change subtitles. Whoever manages the
// Library without the Settings permission learns it from the title's answer.
func TestTurnDownOtherAppsSubtitle(t *testing.T) {
	t.Parallel()
	r := newAskRig(t)
	r.owner.call("PUT", "/api/v1/users/"+itoa(r.ana.id), `{"perms":["ask","manage_library"]}`, 200)
	titleID, fileID, lib := subtitleMovie(t, r.st)
	var rel string
	if err := r.st.Read().QueryRow("SELECT relative_path FROM files WHERE id = ?", fileID).Scan(&rel); err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(lib, filepath.FromSlash(strings.TrimSuffix(rel, filepath.Ext(rel))+".en.srt"))
	const theirs = "1\n00:00:01,000 --> 00:00:02,000\nHello there\n\n"
	fake := httptest.NewServer(fakesite.Lab())
	t.Cleanup(fake.Close)
	r.owner.call("POST", "/api/v1/subtitle-sites", `{"kind": "fake", "url": "`+fake.URL+`", "allow_local_network": true, "limits": {"gap_ms": 1, "per_window": 100, "window_seconds": 3600}}`, 201)
	r.owner.call("PUT", "/api/v1/settings/subtitles", `{"languages": [{"language": "en"}]}`, 200)
	tok := accounts.IssuePluginToken("turner", []string{"library.read", "files.subtitles.change"})
	t.Cleanup(func() { accounts.RevokePluginToken("turner") })
	plugin := stubPlugin{t: t, base: r.srv.URL, tok: tok}
	path := "/api/v1/titles/" + itoa(titleID) + "/subtitles"
	present := func(want bool) int64 {
		t.Helper()
		var tv struct {
			Allowed *bool `json:"turn_down_found"`
			Files   []struct {
				Subtitles []struct {
					ID                   int64
					Place, Origin, State string
				}
			}
		}
		decodeJSON(t, r.ana.call("GET", path, "", 200), &tv)
		if tv.Allowed == nil || *tv.Allowed != want {
			t.Fatalf("turn_down_found: %v, want %v", tv.Allowed, want)
		}
		for _, x := range tv.Files[0].Subtitles {
			if x.Place == "beside" && x.State == "present" && x.Origin == "found" {
				return x.ID
			}
		}
		t.Fatalf("no subtitle beside the video: %+v", tv)
		return 0
	}
	put := func() {
		t.Helper()
		if err := os.WriteFile(full, []byte(theirs), 0o666); err != nil {
			t.Fatal(err)
		}
		r.owner.call("POST", "/api/v1/files/"+itoa(fileID)+"/subtitles/choices", "", 200) // looks at the folder first
	}
	put()
	down := "/api/v1/subtitles/" + itoa(present(false)) + "/turn-down"
	r.ana.call("POST", down, `{}`, 400)
	if code, b := plugin.do("POST", down, map[string]any{}); code != 400 || !strings.Contains(string(b), "only a subtitle HolyArrs fetched") {
		t.Fatalf("plugin while off: %d %s", code, b)
	}
	if b, err := os.ReadFile(full); err != nil || string(b) != theirs {
		t.Fatalf("changed while off: %v %q", err, b)
	}
	r.owner.call("PUT", "/api/v1/settings/subtitles", `{"turn_down_found": true}`, 200)
	present(true)
	r.ana.call("POST", down, `{"reason": "wrong film"}`, 204)
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
	put()
	down = "/api/v1/subtitles/" + itoa(present(true)) + "/turn-down"
	if code, b := plugin.do("POST", down, map[string]any{}); code != 204 {
		t.Fatalf("plugin while on: %d %s", code, b)
	}
}
