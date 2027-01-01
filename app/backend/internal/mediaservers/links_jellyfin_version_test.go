package mediaservers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const (
	hashLink = "http://jf.example/web/#/details?id=mv-9&serverId=srv-1"
	bangLink = "http://jf.example/web/index.html#!/details?id=mv-9&serverId=srv-1"
)

// versionServer plays a Jellyfin holding one movie (tmdb 329865) whose system
// info is whatever info holds; reads counts the system info reads.
func versionServer(t *testing.T, info *atomic.Value, reads *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/System/Info":
			reads.Add(1)
			_, _ = w.Write([]byte(info.Load().(string)))
		case "/Items":
			_, _ = w.Write([]byte(`{"Items":[{"Id":"mv-9","ProviderIds":{"Tmdb":"329865"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func versionWorld(t *testing.T, info *atomic.Value, reads *atomic.Int32) (*Linker, int64) {
	t.Helper()
	w := newWorld(t)
	setTitleIDs(t, w, w.title, map[string]string{"tmdb": "329865"})
	srv := versionServer(t, info, reads)
	if _, err := Add(context.Background(), w.s, w.v, Input{Name: "Home", Kind: "jellyfin", URL: srv.URL, Token: tok, WebURL: "http://jf.example"}, domain.System); err != nil {
		t.Fatal(err)
	}
	return &Linker{Store: w.s, Vault: w.v}, w.title
}

func wantLink(t *testing.T, l *Linker, title int64, want string) {
	t.Helper()
	got, err := l.WatchLinks(context.Background(), title)
	if err != nil || len(got) != 1 || got[0].URL != want {
		t.Fatalf("got %+v %v, want %s", got, err, want)
	}
}

// Jellyfin before 10.9 gets the link its web app understands. A version that
// is missing or makes no sense keeps the current link, never no link.
func TestWatchLinksJellyfinVersion(t *testing.T) {
	for _, c := range []struct{ name, info, want string }{
		{"10.7", `{"Id":"srv-1","Version":"10.7.7"}`, bangLink},
		{"10.8.0", `{"Id":"srv-1","Version":"10.8.0"}`, bangLink},
		{"10.8.13", `{"Id":"srv-1","Version":"10.8.13"}`, bangLink},
		{"10.9", `{"Id":"srv-1","Version":"10.9.0"}`, hashLink},
		{"10.10", `{"Id":"srv-1","Version":"10.10.7"}`, hashLink},
		{"next major", `{"Id":"srv-1","Version":"12.0.0"}`, hashLink},
		{"missing", `{"Id":"srv-1"}`, hashLink},
		{"empty", `{"Id":"srv-1","Version":""}`, hashLink},
		{"words", `{"Id":"srv-1","Version":"unstable"}`, hashLink},
		{"one number", `{"Id":"srv-1","Version":"10"}`, hashLink},
		{"not text", `{"Id":"srv-1","Version":10.8}`, hashLink},
	} {
		t.Run(c.name, func(t *testing.T) {
			var info atomic.Value
			var reads atomic.Int32
			info.Store(c.info)
			l, title := versionWorld(t, &info, &reads)
			wantLink(t, l, title, c.want)
		})
	}
}

// The version is kept as long as the item list, so a title page costs no
// extra call, and an upgraded server gets the new link once that list is
// read again, without a restart.
func TestWatchLinksJellyfinUpgrade(t *testing.T) {
	var info atomic.Value
	var reads atomic.Int32
	info.Store(`{"Id":"srv-1","Version":"10.8.13"}`)
	l, title := versionWorld(t, &info, &reads)
	wantLink(t, l, title, bangLink)

	info.Store(`{"Id":"srv-1","Version":"10.9.0"}`)
	wantLink(t, l, title, bangLink)
	if reads.Load() != 1 {
		t.Fatalf("system info read %d times for two page opens, want 1", reads.Load())
	}

	l.watch.mu.Lock()
	for k, ix := range l.watch.m {
		ix.at = time.Now().Add(-indexKeep)
		l.watch.m[k] = ix
	}
	l.watch.mu.Unlock()
	wantLink(t, l, title, hashLink)
	if reads.Load() != 2 {
		t.Fatalf("system info read %d times after the list expired, want 2", reads.Load())
	}
}
