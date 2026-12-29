package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	setupmod "github.com/HolyArrs/holyarrs/app/backend/internal/setup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// A site from the list in the config file: its key can be changed there, and
// the Source keeps the type and address it was saved with.
func TestConfigFileChangesTheKeyOfANamedSite(t *testing.T) {
	list := map[string]*cards.Card{}
	for _, uses := range []string{"torznab", "rss"} {
		feed := ""
		if uses == "rss" {
			feed = `"feed":"/feed.xml?pass={key}",`
		}
		c, err := cards.Parse([]byte(`{"format":2,"uses":"` + uses + `",` + feed + `"id":"named-` + uses + `","name":"Named","about":"x","languages":["en"],"kinds":["tv"],"private":true,"addresses":["https://named.test"],"sign_in":{"type":"key"},"pacing":{"gap_ms":500,"per_hour":1,"timeout_ms":2000},"maintainers":["t"]}`))
		if err != nil {
			t.Fatal(err)
		}
		list[c.ID] = c
	}
	defer cards.UseForTest(list)()
	clearEnvSetupVars(t)
	k := envSetupKey()
	t.Setenv("TEST_API_KEY", k)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	t.Setenv(accounts.EnvAPIKey, envSetupFile(t, k+"\n"))
	dir, file := t.TempDir(), filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(setupmod.EnvConfigFile, file)
	body := "version: 1\nsources:\n"
	for id := range list {
		body += "  - name: " + id + "\n    format: site\n    site: " + id + "\n    api_key: {from_env: TEST_SITE_KEY}\n"
	}
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ key, want string }{
		{"first-key-81", "2 added, 0 changed, 0 already right, 0 failed"},
		{"second-key-82", "0 added, 2 changed, 0 already right, 0 failed"},
		{"second-key-82", "0 added, 0 changed, 2 already right, 0 failed"},
	} {
		t.Setenv("TEST_SITE_KEY", c.key)
		out := startWithConfig(t, dir, func(get func(string) string) {
			got := get("/api/v1/sources")
			for _, want := range []string{`"format":"torznab"`, `"format":"rss"`, `named.test/feed.xml`} {
				if !strings.Contains(got, want) || strings.Contains(got, "feed.xml/") || strings.Contains(got, c.key) {
					t.Errorf("want %s in %s", want, got)
				}
			}
		})
		if !strings.Contains(out, c.want) || strings.Contains(out, c.key) {
			t.Errorf("want %q in %s", c.want, out)
		}
	}
}

// No card ships with HolyArrs, so the tests put the sample ones in use.
func init() {
	all := map[string]*cards.Card{}
	files, _ := filepath.Glob("../../internal/sources/testdata/cards/*.json")
	for _, f := range files {
		c, err := cards.Load(f)
		if err != nil {
			panic(err)
		}
		all[c.ID] = c
	}
	cards.UseForTest(all)
}

// A new install whose file names a site: the file waits a moment for the first
// site list, says so when it doesn't come, and saves the Source and finishes
// setup when it does, with no restart. Offline, the start doesn't wait.
func TestConfigFileWaitsForTheSiteList(t *testing.T) {
	clearEnvSetupVars(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	raw, err := os.ReadFile("../../internal/sources/testdata/cards/knaben.json")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"format": 1, "counter": 5, "cards": []json.RawMessage{raw}})
	list, _ := json.Marshal(map[string][]byte{"payload": payload, "signature": ed25519.Sign(priv, payload)})
	var there atomic.Bool
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !there.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write(list)
	}))
	t.Cleanup(site.Close)
	var u *cards.Updater
	cardsTest = func(x *cards.Updater) {
		x.URL, x.HTTP, x.Keys, u = site.URL, site.Client(), []ed25519.PublicKey{pub}, x
	}
	t.Cleanup(func() { cardsTest = nil })
	k := envSetupKey()
	t.Setenv("TEST_API_KEY", k)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	t.Setenv(accounts.EnvAPIKey, envSetupFile(t, k+"\n"))
	file := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(setupmod.EnvConfigFile, file)
	if err := os.WriteFile(file, []byte("version: 1\nsources:\n  - name: K\n    format: site\n    site: knaben\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const waiting = `"setup_open":true`
	t.Run("offline", func(t *testing.T) {
		defer cards.EmptyForTest()()
		t.Setenv("HOLYARRS_OFFLINE", "on")
		start := time.Now()
		out := startWithConfig(t, t.TempDir(), func(get func(string) string) {
			if got := get("/api/v1/auth/state"); !strings.Contains(got, waiting) {
				t.Errorf("setup was marked done: %s", got)
			}
		})
		if !strings.Contains(out, "has not got the newest site list yet") || strings.Contains(out, "taken off the list") || time.Since(start) > siteListLimit {
			t.Errorf("%v: %s", time.Since(start), out)
		}
	})
	t.Run("there at the first look", func(t *testing.T) {
		defer cards.EmptyForTest()()
		there.Store(true)
		out := startWithConfig(t, t.TempDir(), func(get func(string) string) {
			if got := get("/api/v1/sources"); !strings.Contains(got, `"site":"knaben"`) {
				t.Errorf("sources %s", got)
			}
		})
		if !strings.Contains(out, "1 added, 0 changed, 0 already right, 0 failed") {
			t.Error(out)
		}
	})
	t.Run("late", func(t *testing.T) {
		defer cards.EmptyForTest()()
		there.Store(false)
		out := startWithConfig(t, t.TempDir(), func(get func(string) string) {
			if got := get("/api/v1/sources"); strings.Contains(got, "knaben") {
				t.Errorf("sources %s", got)
			}
			there.Store(true)
			<-u.LookForTest()
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				if strings.Contains(get("/api/v1/sources"), `"site":"knaben"`) && !strings.Contains(get("/api/v1/auth/state"), waiting) {
					return
				}
				if time.Now().After(end) {
					t.Fatalf("not applied when the list came: %s %s", get("/api/v1/sources"), get("/api/v1/auth/state"))
				}
			}
		})
		if !strings.Contains(out, "0 added, 0 changed, 0 already right, 1 failed") || !strings.Contains(out, "1 added, 0 changed, 0 already right, 0 failed") {
			t.Error(out)
		}
	})
}
