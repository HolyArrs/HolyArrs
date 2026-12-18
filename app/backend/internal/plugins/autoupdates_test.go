package plugins_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
)

// counted is a list address that only counts what is asked of it.
func counted(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); http.NotFound(w, r) }))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func autoEngine(t *testing.T, srv *httptest.Server) *plugins.Engine {
	t.Helper()
	return &plugins.Engine{Dir: filepath.Join(t.TempDir(), "plugins"), ListURL: srv.URL + "/", HTTP: srv.Client(), BlockEvery: 5 * time.Millisecond,
		Keys: []ed25519.PublicKey{make([]byte, ed25519.PublicKeySize)}}
}

func runFor(f func(ctx context.Context)) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	f(ctx)
}

func TestAutoUpdatesOffFetchesNoPluginLists(t *testing.T) {
	t.Setenv("HOLYARRS_ADDON_UPDATES", "off")
	srv, hits := counted(t)
	e := autoEngine(t, srv)
	runFor(e.Run)
	if n := hits.Load(); n != 0 {
		t.Fatalf("plugin list and blocklist asked %d times while off", n)
	}
	if ov, err := e.List(context.Background()); err != nil || ov.AutoUpdates || ov.Offline {
		t.Fatalf("overview auto_updates/offline = %+v, %v; want false/false", ov, err)
	}
}

func TestAutoUpdatesOffFetchesNoLanguagePacks(t *testing.T) {
	t.Setenv("HOLYARRS_ADDON_UPDATES", "off")
	srv, hits := counted(t)
	e := autoEngine(t, srv)
	l := &plugins.Languages{Dir: filepath.Join(t.TempDir(), "languages"), Engine: e}
	runFor(func(ctx context.Context) { l.Keep(ctx, func() []string { return []string{"es"} }) })
	if n := hits.Load(); n != 0 {
		t.Fatalf("language list asked %d times while off", n)
	}
}

// HOLYARRS_ADDON_UPDATES=off alone still lets a Refresh press fetch.
func TestManualRefreshStillWorksWhileOff(t *testing.T) {
	t.Setenv("HOLYARRS_ADDON_UPDATES", "off")
	srv, hits := counted(t)
	e := autoEngine(t, srv)
	_, _ = e.Refresh(context.Background())
	if hits.Load() == 0 {
		t.Fatal("Refresh asked nothing; a press must still fetch")
	}
}

// Offline mode stops the automatic checks, Refresh and installs.
func TestOfflineStopsRefreshAndInstall(t *testing.T) {
	t.Setenv("HOLYARRS_OFFLINE", "on")
	srv, hits := counted(t)
	e := autoEngine(t, srv)
	runFor(e.Run)
	if _, err := e.Refresh(context.Background()); !errors.Is(err, outbound.ErrOffline) {
		t.Fatalf("Refresh err = %v; want ErrOffline", err)
	}
	if _, err := e.Install(context.Background(), "x"); !errors.Is(err, outbound.ErrOffline) {
		t.Fatalf("Install err = %v; want ErrOffline", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d requests while offline", n)
	}
	if ov, err := e.List(context.Background()); err != nil || ov.AutoUpdates || !ov.Offline {
		t.Fatalf("overview = %+v, %v; want auto_updates false, offline true", ov, err)
	}
}

func TestAutoUpdatesDefaultAndEnv(t *testing.T) {
	srv, _ := counted(t)
	t.Setenv("HOLYARRS_ADDON_UPDATES", "")
	t.Setenv("HOLYARRS_OFFLINE", "")
	if !autoEngine(t, srv).AutoUpdatesOn() {
		t.Fatal("default must be on")
	}
	t.Setenv("HOLYARRS_ADDON_UPDATES", "off")
	if autoEngine(t, srv).AutoUpdatesOn() {
		t.Fatal("HOLYARRS_ADDON_UPDATES=off must turn it off")
	}
}

// Turning metadata off leaves add-on updates alone.
func TestMetadataOffLeavesAddonUpdatesOn(t *testing.T) {
	t.Setenv("HOLYARRS_METADATA_MODE", "off")
	t.Setenv("HOLYARRS_ADDON_UPDATES", "")
	t.Setenv("HOLYARRS_OFFLINE", "")
	srv, hits := counted(t)
	e := autoEngine(t, srv)
	runFor(e.Run)
	if hits.Load() == 0 {
		t.Fatal("metadata off stopped the plugin list check")
	}
}
