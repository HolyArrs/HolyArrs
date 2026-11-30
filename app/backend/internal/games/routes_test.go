package games

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// TestMain fails a full run of this package when a route it registers was
// never served to a test request.
func TestMain(m *testing.M) {
	os.Exit(webserver.CheckRouteHits(m.Run(), "."))
}

func call(t *testing.T, srv *httptest.Server, method, path, body string, want int, out any) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: %d %s, want %d", method, path, resp.StatusCode, b, want)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, b)
		}
	}
}

func TestEveryRoute(t *testing.T) {
	r := newRig(t)
	rt := webserver.NewRouter()
	(&Handlers{Service: r.s}).Routes(rt)
	srv := httptest.NewServer(webserver.RecordRouteHits(rt.Mux()))
	defer srv.Close()

	var st Settings
	call(t, srv, "GET", "/api/v1/settings/games", "", 200, &st)
	if st.Lookup != "rawg" || !st.RAWGKeySet || st.Folder != r.folder {
		t.Fatalf("settings %+v", st)
	}
	st.Preferred = []string{" good ", "good"}
	b, _ := json.Marshal(st)
	call(t, srv, "PUT", "/api/v1/settings/games", string(b), 200, &st)
	if len(st.Preferred) != 1 || st.Preferred[0] != "good" || !st.RAWGKeySet {
		t.Fatalf("saved %+v", st)
	}
	call(t, srv, "PUT", "/api/v1/settings/games", `{"folder":"relative/path"}`, 400, nil)

	var plats []Platform
	call(t, srv, "GET", "/api/v1/games/platforms", "", 200, &plats)
	if len(plats) < 10 || plats[0].Slug != "pc" {
		t.Fatalf("platforms %+v", plats)
	}
	call(t, srv, "GET", "/api/v1/games/lookup", "", 400, nil)

	var g Game
	call(t, srv, "POST", "/api/v1/games", `{"source":"rawg","source_id":"3504","platform":"pc"}`, 201, &g)
	call(t, srv, "POST", "/api/v1/games", `{"source":"rawg","source_id":"3504","platform":"pc"}`, 409, nil)
	call(t, srv, "POST", "/api/v1/games", `{"source":"steam","source_id":"1"}`, 400, nil)
	id := fmt.Sprint(g.ID)

	var list []ListItem
	call(t, srv, "GET", "/api/v1/games", "", 200, &list)
	if len(list) != 1 || list[0].Name != "Celeste" {
		t.Fatalf("list %+v", list)
	}
	var v GameView
	call(t, srv, "PUT", "/api/v1/games/"+id, `{"auto_search":false}`, 200, &v)
	if v.AutoSearch {
		t.Fatal("auto search still on")
	}
	call(t, srv, "POST", "/api/v1/games/"+id+"/refresh", "", 200, &v)
	if v.Summary != "Climb." {
		t.Fatalf("refresh %+v", v)
	}

	r.results("Celeste-GROUP", "Celeste.Other.Edition-GROUP")
	var out Outcome
	call(t, srv, "POST", "/api/v1/games/"+id+"/search", "", 200, &out)
	if out.Sent != nil || len(out.Releases) != 2 {
		t.Fatalf("a search without pick sent something: %+v", out)
	}
	call(t, srv, "POST", "/api/v1/games/releases/"+fmt.Sprint(out.Releases[1].ID)+"/turn-down", "", 204, nil)
	var d Download
	call(t, srv, "POST", "/api/v1/games/releases/"+fmt.Sprint(out.Releases[0].ID)+"/pick", "", 200, &d)
	if d.ReleaseName != "Celeste-GROUP" || len(r.sender.sent) != 1 {
		t.Fatalf("pick %+v", d)
	}
	call(t, srv, "POST", "/api/v1/games/"+id+"/look-again", "", 409, nil)
	call(t, srv, "GET", "/api/v1/games/"+id, "", 200, &v)
	if v.State != StateDownloading || len(v.Downloads) != 1 || !v.Releases[1].TurnedDown {
		t.Fatalf("view %+v", v)
	}
	r.sender.job.State = "failed"
	if err := r.s.FollowPass(context.Background()); err != nil {
		t.Fatal(err)
	}
	call(t, srv, "POST", "/api/v1/games/"+id+"/look-again", "", 200, &v)
	call(t, srv, "DELETE", "/api/v1/games/"+id, "", 204, nil)
	call(t, srv, "GET", "/api/v1/games/"+id, "", 404, nil)
	call(t, srv, "GET", "/api/v1/games/x", "", 400, nil)
}

func TestLookupRouteNeedsKeys(t *testing.T) {
	r := newRig(t)
	if err := r.s.Secrets.SetSetting(context.Background(), settingGroup, keyRAWG, "", database.System); err != nil {
		t.Fatal(err)
	}
	rt := webserver.NewRouter()
	(&Handlers{Service: r.s}).Routes(rt)
	srv := httptest.NewServer(webserver.RecordRouteHits(rt.Mux()))
	defer srv.Close()
	call(t, srv, "GET", "/api/v1/games/lookup?q=celeste", "", 422, nil)
}
