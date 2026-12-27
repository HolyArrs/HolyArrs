package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSiteFactsCoverEverySite(t *testing.T) {
	facts := siteFacts()
	for _, s := range Sites() {
		if facts[s.ID].About == "" {
			t.Errorf("%s has no description", s.ID)
		}
	}
}

func TestSiteStatusesReadOnceAndKeepLastGood(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"nyaa":{"ok":true,"code":200,"at":"2026-12-14T12:00:00Z"}}`))
	}))
	defer srv.Close()
	old := statusURL
	statusURL = srv.URL
	siteStatusCache.at, siteStatusCache.data = time.Time{}, nil
	defer func() { statusURL = old; siteStatusCache.at, siteStatusCache.data = time.Time{}, nil }()

	came := make(chan struct{}, 4)
	changed := func() { came <- struct{}{} }
	if got := siteStatuses(context.Background(), changed); got != nil {
		t.Fatalf("the first answer waited for the read: %+v", got)
	}
	select {
	case <-came:
	case <-time.After(10 * time.Second):
		t.Fatal("open pages were not told of the results")
	}
	if got := siteStatuses(context.Background(), changed); !got["nyaa"].OK || got["nyaa"].Code != 200 {
		t.Fatalf("got %+v", got)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("fetched %d times, want 1", n)
	}
}
