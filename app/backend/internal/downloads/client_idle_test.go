package downloads

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestClientIdleTimeoutAndCloseEngineIdle(t *testing.T) {
	c := Client("http://127.0.0.1:8080", true)
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", c.Transport)
	}
	if tr.IdleConnTimeout != 90*time.Second {
		t.Fatalf("IdleConnTimeout = %v, want 90s", tr.IdleConnTimeout)
	}
	if tr.MaxIdleConns != 8 {
		t.Fatalf("MaxIdleConns = %d, want 8", tr.MaxIdleConns)
	}

	var idleSeen, closedSeen atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("v5.0.0"))
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		switch s {
		case http.StateIdle:
			idleSeen.Add(1)
		case http.StateClosed:
			closedSeen.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	// Warm an idle keep-alive connection and verify closeEngineIdle closes it.
	hc := Client(srv.URL, true)
	resp, err := hc.Get(srv.URL + "/api/v2/app/version")
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	_ = resp.Body.Close()
	deadline := time.Now().Add(2 * time.Second)
	for idleSeen.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if idleSeen.Load() == 0 {
		t.Fatal("expected connection to enter StateIdle")
	}

	q := NewQbittorrentKey(srv.URL, "key", hc)
	closeEngineIdle(q)
	deadline = time.Now().Add(2 * time.Second)
	for closedSeen.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if closedSeen.Load() == 0 {
		t.Fatal("expected closeEngineIdle to close idle TCP connection")
	}
}

func TestManagerForgetClosesEvictedIdleConnections(t *testing.T) {
	var closedSeen atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateClosed {
			closedSeen.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	hc := Client(srv.URL, true)
	resp, err := hc.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET failed: %v", err)
	}
	_ = resp.Body.Close()

	m := &Manager{
		engines: map[int64]Engine{
			7: NewQbittorrentKey(srv.URL, "k", hc),
		},
	}
	m.Forget(7)

	deadline := time.Now().Add(2 * time.Second)
	for closedSeen.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if closedSeen.Load() == 0 {
		t.Fatal("expected Manager.Forget to close evicted engine idle connections")
	}
}

func TestCheckTypedClosesEphemeralEngineIdle(t *testing.T) {
	var closedSeen atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.0.0"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateClosed {
			closedSeen.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	m := &Manager{}
	saved := domain.Downloader{
		ID:         1,
		Name:       "qbit",
		Protocol:   "torrent",
		Adapter:    "qbittorrent",
		URL:        srv.URL,
		AllowLocal: true,
	}
	allowLocal := true
	in := Input{
		Name:       "qbit",
		Adapter:    "qbittorrent",
		URL:        srv.URL,
		AllowLocal: &allowLocal,
		Secret:     "test-key",
	}
	_, _, err := m.CheckTyped(context.Background(), saved, in)
	if err != nil {
		t.Fatalf("CheckTyped failed: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for closedSeen.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if closedSeen.Load() == 0 {
		t.Fatal("expected CheckTyped to close ephemeral idle TCP connection")
	}
}
