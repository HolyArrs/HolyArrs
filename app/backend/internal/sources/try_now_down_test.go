package sources

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

func refusedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// Try now pressed again and again while the address is down: it stays paused,
// and says why from a real call (#3737).
func TestTryNowWhileDownStaysPaused(t *testing.T) {
	outbound.Reset()
	f := seed(t, "http://"+refusedAddr(t))
	s := &Searcher{Store: f.s}
	h := &Handlers{Store: f.s, Search: func() *Searcher { return s }}
	for i := 1; i <= 5; i++ {
		var src domain.Source
		if err := database.Get(t.Context(), f.s.Read(), "sources", f.srcID, &src); err != nil {
			t.Fatal(err)
		}
		h.runTest(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), src, true)
		if err := database.Get(t.Context(), f.s.Read(), "sources", f.srcID, &src); err != nil {
			t.Fatal(err)
		}
		if src.State != "paused" || src.Extra["cause"] == "" {
			t.Fatalf("press %d: state %s, cause %q", i, src.State, src.Extra["cause"])
		}
	}
}

// An unanswered address cut off by a short time limit never got a connection,
// and one that connected and then said nothing did (#3737).
func TestUnreachedIsNeverConnected(t *testing.T) {
	outbound.Reset()
	cfg := Config{URL: "http://192.0.2.1:9696", Format: "torznab", Protocol: "torrent", AllowLocal: true, Timeout: time.Second}
	if _, err := New(cfg).Test(t.Context()); !unreached(err) {
		t.Errorf("unanswered: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() // accepts nothing: the system completes the connection
	cfg.URL = "http://" + ln.Addr().String()
	if _, err := New(cfg).Test(t.Context()); err == nil || unreached(err) {
		t.Errorf("connected but silent: %v", err)
	}
}

// With its own proxy, a name the server could not look up just now is no
// connection, not a block (#3737).
func TestUnreachedNameServerWithProxy(t *testing.T) {
	outbound.Reset()
	proxy, _ := url.Parse("http://" + refusedAddr(t))
	c := New(Config{URL: "http://indexer.test/api", Format: "torznab", Protocol: "torrent", AllowLocal: true, Proxy: proxy, ProxyAllowLocal: true,
		resolve: func(context.Context, string) ([]net.IP, error) {
			return nil, &net.DNSError{Err: "server misbehaving", Name: "indexer.test", IsTemporary: true}
		}})
	if _, err := c.Test(t.Context()); !unreached(err) {
		t.Fatalf("%v", err)
	}
}

// A long wait saved before a restart is tried once right after it (#3737).
func TestOldLongWaitTriedAtStart(t *testing.T) {
	keep := startedAt
	t.Cleanup(func() { startedAt = keep })
	outbound.Reset()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	f := seed(t, srv.URL)
	exec(t, f, `UPDATE sources SET state = 'paused', pause_reason = 'down', paused_until = ?, extra = json_set(extra, '$.failures', '9')`,
		database.FormatTime(time.Now().Add(5*time.Hour)))
	startedAt = time.Now()
	if err := (&Searcher{Store: f.s}).RetryStartup(t.Context()); err != nil {
		t.Fatal(err)
	}
	var src domain.Source
	if err := database.Get(t.Context(), f.s.Read(), "sources", f.srcID, &src); err != nil {
		t.Fatal(err)
	}
	if left := time.Until(*src.PausedUntil); left > Backoff(1) {
		t.Fatalf("still waits %s", left.Round(time.Second))
	}
}
