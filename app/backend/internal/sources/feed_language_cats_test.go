package sources

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// A Newznab indexer lists its language sections (5100 TV - DE) as top-level
// categories. A feed asked for 5000 must reach them, as a search does.
func TestFeedWidensToLanguageSections(t *testing.T) {
	var mu sync.Mutex
	var cats []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(`<caps><searching><search available="yes"/></searching><categories>` +
				`<category id="5000" name="TV"><subcat id="5030"/></category>` +
				`<category id="5100" name="TV - DE"><subcat id="5130"/></category>` +
				`<category id="2000" name="Movies"/><category id="2100" name="Movies - DE"/></categories></caps>`))
			return
		}
		mu.Lock()
		cats = append(cats, r.URL.Query().Get("cat"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<rss><channel></channel></rss>`))
	}))
	defer srv.Close()
	c := New(Config{URL: srv.URL, Format: "newznab", AllowAddr: func(net.IP) bool { return true }})
	if _, err := c.Feed(context.Background(), []int{5000}); err != nil {
		t.Fatal(err)
	}
	if len(cats) != 1 || cats[0] != "5000,5030,5100,5130" {
		t.Fatalf("feed cat = %v", cats)
	}
}

// A caps failure must not break the feed: it goes out as asked.
func TestFeedKeepsCategoriesWhenCapsFail(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			http.Error(w, "no", 500)
			return
		}
		got = r.URL.Query().Get("cat")
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<rss><channel></channel></rss>`))
	}))
	defer srv.Close()
	c := New(Config{URL: srv.URL, Format: "newznab", AllowAddr: func(net.IP) bool { return true }})
	if _, err := c.Feed(context.Background(), []int{2000}); err != nil {
		t.Fatal(err)
	}
	if got != "2000" {
		t.Fatalf("cat = %q", got)
	}
}
