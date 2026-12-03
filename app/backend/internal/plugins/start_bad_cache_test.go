package plugins_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins/pluginstest"
)

// An install whose cached lists fail the check at start-up (signed with an
// older key, or damaged or missing) fetches the lists first and starts.
func TestStartEnabledRefreshesBadCache(t *testing.T) {
	for _, tc := range []struct {
		name string
		hurt func(t *testing.T, dir string)
	}{
		{"signature", func(t *testing.T, dir string) {
			write(t, dir, "blocklist.json", `{"kind":"blocklist","counter":1,"signature":"AAAA"}`)
		}},
		{"damaged", func(t *testing.T, dir string) { write(t, dir, "blocklist.json", `not json`) }},
		{"missing", func(t *testing.T, dir string) { _ = os.Remove(filepath.Join(dir, "blocklist.json")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ls, pub := newListServer(t)
			e, _ := newEngine(t, ls, pub)
			if _, err := e.Install(context.Background(), "tailscale"); err != nil {
				t.Fatal(err)
			}
			e.StopAll()
			tc.hurt(t, e.Dir)
			run := &pluginstest.FakeRunner{}
			e2 := &plugins.Engine{Dir: e.Dir, ListURL: e.ListURL, Keys: e.Keys, Runner: run, HTTP: e.HTTP}
			defer e2.StopAll()
			e2.StartEnabled()
			if len(run.Starts) != 1 {
				t.Fatalf("plugin not started after refresh: %d", len(run.Starts))
			}
		})
	}
}

// With no way to fetch, the plugins stay off with a plain reason and start
// once a later check works; one the owner stopped stays stopped.
func TestStartEnabledOfflineThenCheck(t *testing.T) {
	ls, pub := newListServer(t)
	e, _ := newEngine(t, ls, pub)
	if _, err := e.Install(context.Background(), "tailscale"); err != nil {
		t.Fatal(err)
	}
	e.StopAll()
	write(t, e.Dir, "blocklist.json", `not json`)
	run := &pluginstest.FakeRunner{}
	e2 := &plugins.Engine{Dir: e.Dir, ListURL: "https://127.0.0.1:1/list", Keys: e.Keys, Runner: run, HTTP: e.HTTP}
	defer e2.StopAll()
	e2.StartEnabled()
	if len(run.Starts) != 0 {
		t.Fatal("started with bad lists")
	}
	p := row(t, call(t, mux(e2), "GET", "/api/v1/plugins", http.StatusOK), "tailscale")
	if p["enabled"] != false || !strings.Contains(p["disabled_reason"].(string), "plugins.holyarrs.com can be reached") {
		t.Fatalf("reason: %v", p)
	}
	e2.ListURL = ls.srv.URL + "/list"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e2.Run(ctx)
	for i := 0; i < 100 && len(run.Starts) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if len(run.Starts) != 1 {
		t.Fatal("not started after the check worked")
	}

	// Stopped by the owner: a later check leaves it off.
	if err := e2.Stop("tailscale"); err != nil {
		t.Fatal(err)
	}
	if err := e2.CheckBlocklist(context.Background()); err != nil {
		t.Fatal(err)
	}
	e3 := &plugins.Engine{Dir: e.Dir, ListURL: e2.ListURL, Keys: e.Keys, Runner: &pluginstest.FakeRunner{}, HTTP: e.HTTP}
	defer e3.StopAll()
	e3.StartEnabled()
	p = row(t, call(t, mux(e3), "GET", "/api/v1/plugins", http.StatusOK), "tailscale")
	if p["enabled"] != false {
		t.Fatalf("owner-stopped plugin started: %v", p)
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
