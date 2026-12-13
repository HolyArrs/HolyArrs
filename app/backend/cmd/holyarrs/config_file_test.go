package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	setupmod "github.com/HolyArrs/holyarrs/app/backend/internal/setup"
)

type lockedLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// startWithConfig runs one start of the app over dir, calls use while it is up
// and stops it.
func startWithConfig(t *testing.T, dir string, use func(get func(string) string)) string {
	t.Helper()
	out := &lockedLog{}
	prev := log.Writer()
	log.SetOutput(out)
	defer log.SetOutput(prev)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	ready := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, config{ConfigDir: dir, Addr: addr}, runOpts{ready: func(*jobs.Registry, string) { close(ready) }})
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("serve ended: %v", err)
	case <-time.After(60 * time.Second):
		t.Fatalf("the app did not start: %s", out.String())
	}
	key := os.Getenv("TEST_API_KEY")
	use(func(path string) string {
		req, _ := http.NewRequest("GET", "http://"+addr+path, nil)
		req.Header.Set(accounts.APIKeyHeader, key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s: %d %s", path, resp.StatusCode, b)
		}
		return string(b)
	})
	return out.String()
}

func TestConfigFileSetsUpAndAppliesAgain(t *testing.T) {
	clearEnvSetupVars(t)
	k := envSetupKey()
	t.Setenv("TEST_API_KEY", k)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	t.Setenv(accounts.EnvAPIKey, envSetupFile(t, k+"\n"))
	const password, sourceKey, hook = "qbit-pass-7c1e", "source-key-55ad", "https://127.0.0.1:1/hook/zzq91"
	t.Setenv("TEST_QBIT_PASSWORD", password)
	dir := t.TempDir()
	movies := filepath.ToSlash(t.TempDir())
	file := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(setupmod.EnvConfigFile, file)
	write := func(priority int) {
		body := `version: 1
library_folders:
  - path: ` + movies + `
    kind: movie
    label: Films
downloaders:
  - name: qbit
    kind: qbittorrent
    url: http://127.0.0.1:1
    username: admin
    password_is_not_a_key: x
`
		body = strings.Replace(body, "    password_is_not_a_key: x\n", "    secret: {from_env: TEST_QBIT_PASSWORD}\n    allow_local_network: true\n    priority: "+string(rune('0'+priority))+"\n", 1) +
			`sources:
  - name: feed
    format: torznab
    url: http://127.0.0.1:1/api
    api_key: {from_file: ` + filepath.ToSlash(envSetupFile(t, sourceKey+"\n")) + `}
    allow_local_network: true
alerts:
  - name: hook
    kind: webhook
    url: ` + hook + `
    allow_local_network: true
settings:
  naming:
    rename_on_import: false
  downloaders:
    remove_failed: false
  health:
    low_space_mb: 2048
  title-defaults:
    movie:
      library_folder_id: {id_of_folder: ` + movies + `}
`
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(priority string) func(func(string) string) {
		return func(get func(string) string) {
			for path, want := range map[string]string{
				"/api/v1/library-folders":         `"label":"Films"`,
				"/api/v1/downloaders":             `"priority":` + priority,
				"/api/v1/sources":                 `"name":"feed"`,
				"/api/v1/alerts":                  `"name":"hook"`,
				"/api/v1/settings/naming":         `"rename_on_import":false`,
				"/api/v1/settings/downloaders":    `"remove_failed":false`,
				"/api/v1/settings/health":         `"low_space_mb":2048`,
				"/api/v1/settings/title-defaults": `"library_folder_id":1`,
			} {
				if got := get(path); !strings.Contains(got, want) {
					t.Errorf("%s: want %s in %s", path, want, got)
				}
			}
			var list map[string][]json.RawMessage
			_ = json.Unmarshal([]byte(get("/api/v1/downloaders")), &list)
			if len(list["downloaders"]) != 1 {
				t.Errorf("downloaders: %d", len(list["downloaders"]))
			}
			if got := get("/api/v1/auth/state"); strings.Contains(got, `"setup_open":true`) {
				t.Errorf("the wizard is still open: %s", got)
			}
		}
	}
	var logs strings.Builder
	write(2)
	first := startWithConfig(t, dir, check("2"))
	logs.WriteString(first)
	if !strings.Contains(first, "4 added, 0 changed, 0 already right, 0 failed") {
		t.Errorf("first start: %s", first)
	}
	write(3)
	second := startWithConfig(t, dir, check("3"))
	logs.WriteString(second)
	// Entries with a secret are saved every time, as a saved one can't be read back.
	if !strings.Contains(second, "0 added, 3 changed, 1 already right, 0 failed") {
		t.Errorf("second start: %s", second)
	}
	for _, secret := range []string{password, sourceKey, "zzq91", k} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the log holds a secret: %q", secret)
		}
	}
}

func TestConfigFileRefusalHoldsTheStart(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"a typo", "version: 1\ndownloaders:\n  - name: q\n    ulr: x\n", `unknown key "ulr"`},
		{"an unset variable", "version: 1\nsources:\n  - name: s\n    api_key: {from_env: TEST_NOT_SET}\n", "is not set"},
		{"no version", "settings: {}\n", "version: 1"},
		{"broken", "version: 1\nsources: [\n", "not valid YAML"},
		{"a block that is one id", "version: 1\nsettings:\n  asks: {id_of_folder: /x}\n", "holds keys and values"},
		{"a repeat", "version: 1\nsources:\n  - name: s\n  - name: s\n", "repeats"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := envSetupFile(t, c.body)
			_, err := setupmod.ReadConfigFile(p)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// Every section and settings page takes its values, twice over.
func TestConfigFileEverySection(t *testing.T) {
	clearEnvSetupVars(t)
	k := envSetupKey()
	t.Setenv("TEST_API_KEY", k)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	t.Setenv(accounts.EnvAPIKey, envSetupFile(t, k+"\n"))
	music := filepath.ToSlash(t.TempDir())
	films := filepath.ToSlash(t.TempDir())
	body := `version: 1
pick_rules:
  - name: House rules
    kinds: [movie]
    body:
      steps: [{quality: 1080p_web, allowed: true}]
      good_enough_at: 1080p_web
      protocol: {prefer: either}
      order: quality_then_points
      proper_policy: {mode: take_any}
      language: {}
library_folders:
  - path: ` + music + `/
    kind: music
  - path: ` + films + `
    kind: movie
    default_pick_rules_id: {id_of_pick_rules: House rules}
downloaders:
  - name: tm
    kind: transmission
    url: http://127.0.0.1:1
    allow_local_network: true
media_servers:
  - name: den
    kind: jellyfin
    url: http://127.0.0.1:1
    token: jelly-token-991
    allow_local_network: true
subtitle_sites:
  - name: subs
    kind: subdl
    api_key: subdl-key-1234
outside_lists:
  - name: picks
    kind: tmdb_list
    ref: "8136"
    library_folder_id: null
settings:
  release-gate:
    gate_delay_days: 2
  side-files:
    "on": true
  theme:
    accent: ""
    mode: dark
  search:
    season_pack_upgrade: any
  shows:
    keep_specials: true
  music:
    cache_hours: 48
  subtitles:
    hi_suffix: sdh
  asks:
    movies_per_week: 3
  alerts:
    pack_alerts: each
  ui:
    autoplay_trailers: false
  files:
    holding_days: 9
  watch-history:
    enabled: false
  default-tracks:
    enabled: false
  backups:
    preset: light
  proxy:
    type: ""
  sign-in:
    min_password_length: 8
  ai:
    enabled: false
  old-app-api:
    enabled: false
  hands-off:
    "on": false
  import-folders:
    watch_folders: []
  plex-labels:
    enabled: false
  metadata:
    mode: "off"
  downloaders:
    remove_failed: false
  mdblist-key:
    key: mdblist-key-7731
`
	file := envSetupFile(t, body)
	t.Setenv(setupmod.EnvConfigFile, file)
	dir := t.TempDir()
	for _, n := range []string{"first", "second"} {
		got := startWithConfig(t, dir, func(func(string) string) {})
		for _, line := range strings.Split(got, "\n") {
			if strings.Contains(line, "config file:") {
				t.Log(n, ": ", line)
			}
		}
		if n == "second" && strings.Contains(got, `saved downloaders "tm"`) {
			t.Error("a download app with nothing new was saved again")
		}
		if !strings.Contains(got, " 0 failed") {
			t.Errorf("%s start had failures", n)
		}
	}
}
