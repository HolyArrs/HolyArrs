package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/accounts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	setupmod "github.com/HolyArrs/holyarrs/app/backend/internal/setup"
)

func arrFileKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// heldStart runs a start over dir that must hold the failure page, and
// returns that page.
func heldStart(t *testing.T, dir string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, config{ConfigDir: dir, Addr: addr}, runOpts{ready: func(*jobs.Registry, string) {}})
	}()
	stopped := false
	defer func() {
		if !stopped {
			cancel()
			<-done
		}
	}()
	get := func(path string) (int, string) {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, body := get("/healthz"); strings.Contains(body, `"state":"failed"`) {
			break
		}
		select {
		case err := <-done:
			stopped = true
			t.Fatalf("serve exited instead of holding the page: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the failure page never showed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	code, page := get("/")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("page: %d %s", code, page)
	}
	return page
}

// The keys from old_app_keys work from the first start, a start with the
// same file changes nothing, and a key removed in the app holds the next
// start on the failure page until the file names a new one.
func TestConfigFileOldAppKeys(t *testing.T) {
	clearEnvSetupVars(t)
	k := envSetupKey()
	t.Setenv("TEST_API_KEY", k)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	t.Setenv(accounts.EnvAPIKey, envSetupFile(t, k+"\n"))
	son, rad := arrFileKey(), arrFileKey()
	t.Setenv("TEST_RADARR_KEY", rad)
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(setupmod.EnvConfigFile, file)
	write := func(sonarr string) {
		body := "version: 1\nsettings:\n  old-app-api:\n    enabled: true\nold_app_keys:\n" +
			"  sonarr: {from_file: " + filepath.ToSlash(envSetupFile(t, sonarr+"\n")) + "}\n" +
			"  radarr: {from_env: TEST_RADARR_KEY}\n"
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var addr string
	arr := func(side, key string) int {
		resp, err := http.Get("http://" + addr + "/" + side + "/api/v3/system/status?apikey=" + key)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	var logs bytes.Buffer
	write(son)
	first := startWithConfigAt(t, dir, func(at string, get func(string) string) {
		addr = at
		got := get("/api/v1/settings/old-app-api")
		if strings.Count(got, `"from_file":true`) != 2 || !strings.Contains(got, son[28:]) {
			t.Errorf("card: %s", got)
		}
		if arr("sonarr", son) != 200 || arr("radarr", rad) != 200 {
			t.Errorf("a key from the file is refused")
		}
		if arr("radarr", son) != 401 {
			t.Errorf("a side's key works on the other side")
		}
	})
	logs.WriteString(first)
	if strings.Count(first, "set from the config file") != 2 {
		t.Errorf("first start: %s", first)
	}
	second := startWithConfigAt(t, dir, func(at string, _ func(string) string) {
		addr = at
		if arr("sonarr", son) != 200 {
			t.Errorf("the key stopped after a restart")
		}
		req, _ := http.NewRequest("DELETE", "http://"+addr+"/api/v1/settings/old-app-api/keys/sonarr", nil)
		req.Header.Set(accounts.APIKeyHeader, k)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("remove: %d", resp.StatusCode)
		}
	})
	logs.WriteString(second)
	if strings.Contains(second, "set from the config file") {
		t.Errorf("a start with the same file changed a key: %s", second)
	}
	page := heldStart(t, dir)
	if !strings.Contains(page, "could not be set up") || !strings.Contains(page, "old_app_keys.sonarr") ||
		!strings.Contains(page, "removed or replaced") || strings.Contains(page, son) {
		t.Fatalf("held page: %s", page)
	}
	fresh := arrFileKey()
	write(fresh)
	third := startWithConfigAt(t, dir, func(at string, _ func(string) string) {
		addr = at
		if arr("sonarr", fresh) != 200 || arr("sonarr", son) != 401 {
			t.Errorf("after a new key in the file")
		}
	})
	logs.WriteString(third)
	for _, secret := range []string{son, rad, fresh} {
		if strings.Contains(logs.String(), secret) || strings.Contains(page, secret) {
			t.Errorf("a key reached the log or the page: %s", secret)
		}
	}
}

// A placeholder holds the start on the failure page, which names the side.
func TestConfigFileOldAppKeyPlaceholderHoldsTheStart(t *testing.T) {
	clearEnvSetupVars(t)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	t.Setenv(setupmod.EnvConfigFile, envSetupFile(t, "version: 1\nold_app_keys:\n  radarr: your-radarr-key-here\n"))
	page := heldStart(t, t.TempDir())
	if !strings.Contains(page, "could not be set up") || !strings.Contains(page, "old_app_keys.radarr: the key needs exactly 32 characters") {
		t.Fatalf("held page: %s", page)
	}
}

// A from_file that cannot be read holds the start, and the page, which
// anyone can open, does not show where the secret was looked for.
func TestConfigFileSecretPathStaysOffThePage(t *testing.T) {
	clearEnvSetupVars(t)
	t.Setenv(accounts.EnvOwnerName, "river")
	t.Setenv(accounts.EnvOwnerPassword, envSetupFile(t, "a long enough phrase\n"))
	missing := filepath.ToSlash(filepath.Join(t.TempDir(), "secret-qbit-password"))
	t.Setenv(setupmod.EnvConfigFile, envSetupFile(t, "version: 1\nold_app_keys:\n  sonarr: {from_file: "+missing+"}\n"))
	page := heldStart(t, t.TempDir())
	if !strings.Contains(page, "old_app_keys.sonarr: the file named there cannot be read") || strings.Contains(page, "secret-qbit-password") {
		t.Fatalf("held page: %s", page)
	}
	// check-config is for the operator, so it still names the file.
	var out, errOut bytes.Buffer
	_ = checkConfigCmd([]string{"-file", os.Getenv(setupmod.EnvConfigFile)}, &out, &errOut)
	if !strings.Contains(errOut.String(), missing) {
		t.Fatalf("check-config: %s", errOut.String())
	}
}

// Safe mode leaves the keys alone, so a refused key cannot block it.
func TestConfigFileOldAppKeysNotInSafeMode(t *testing.T) {
	file, err := setupmod.ReadConfigFile(envSetupFile(t, "version: 1\nold_app_keys:\n  sonarr: "+arrFileKey()+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	out := &lockedLog{}
	prev := log.Writer()
	log.SetOutput(out)
	defer log.SetOutput(prev)
	// No sign-in guard at all: safe mode must not reach it.
	if err := applyFileArrKeys(context.Background(), nil, file, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "old_app_keys not applied in safe mode") {
		t.Fatalf("log: %s", out.String())
	}
	if err := applyFileArrKeys(context.Background(), nil, nil, false); err != nil {
		t.Fatal(err)
	}
}

func TestConfigFileOldAppKeysRefused(t *testing.T) {
	son := arrFileKey()
	upper := strings.ToUpper(arrFileKey())
	for _, c := range []struct{ name, body, want string }{
		{"a side that is not one", "old_app_keys:\n  readarr: " + son + "\n", "unknown key old_app_keys.readarr; the sides are sonarr, radarr, lidarr"},
		{"a list", "old_app_keys: [" + son + "]\n", "old_app_keys holds one key per side"},
		{"a placeholder", "old_app_keys:\n  sonarr: changeme\n", "old_app_keys.sonarr: the key needs exactly 32 characters"},
		{"capitals", "old_app_keys:\n  radarr: " + upper + "\n", "old_app_keys.radarr: the key needs"},
		{"one key twice", "old_app_keys:\n  sonarr: " + son + "\n  radarr: " + son + "\n", "old_app_keys.radarr holds the same key as old_app_keys.sonarr"},
		{"an unset variable", "old_app_keys:\n  lidarr: {from_env: TEST_NOT_SET_ARR}\n", "is not set"},
		{"digits only", "old_app_keys:\n  sonarr: 12345678901234567890123456789012\n", "old_app_keys.sonarr reads as a number; put the key in quotes"},
		{"a map", "old_app_keys:\n  sonarr: {key: " + son + "}\n", "old_app_keys.sonarr is the key itself"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := setupmod.ReadConfigFile(envSetupFile(t, "version: 1\n"+c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
			if strings.Contains(err.Error(), son) || strings.Contains(err.Error(), upper) {
				t.Fatalf("the error holds the key: %v", err)
			}
		})
	}
	var out, errOut bytes.Buffer
	good := envSetupFile(t, "version: 1\nold_app_keys:\n  sonarr: {from_file: "+filepath.ToSlash(envSetupFile(t, son+"\n"))+"}\n")
	if code := checkConfigCmd([]string{"-file", good}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "1 old_app_keys") {
		t.Fatalf("check-config: %d %s %s", code, out.String(), errOut.String())
	}
}
