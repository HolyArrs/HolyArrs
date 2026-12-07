package mediaservers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// fakeJellyfin lists its libraries and their titles, like Jellyfin 10.9 to
// 12.x, and records every call. items answers /Items per library id.
func fakeJellyfin(t *testing.T, items map[string]string) (*httptest.Server, func() []call) {
	var mu sync.Mutex
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, call{r.Method, r.URL.Path, r.URL.RawQuery, "", string(b)})
		mu.Unlock()
		if !strings.Contains(r.Header.Get("Authorization"), `Token="`+tok+`"`) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/Library/Media/Updated", r.URL.Path == "/Library/Refresh", strings.HasSuffix(r.URL.Path, "/Refresh"):
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/Library/VirtualFolders":
			_, _ = io.WriteString(w, `[{"Name":"Shows","CollectionType":"tvshows","ItemId":"lib-tv","Locations":["/media/tvshows","/media/uk-shows/"]},`+
				`{"Name":"Movies","CollectionType":"movies","ItemId":"lib-mv","Locations":["/media/movies","/media/shared"]},`+
				`{"Name":"Family","CollectionType":"movies","ItemId":"lib-fam","Locations":["/media/shared"]},`+
				`{"Name":"Collections","CollectionType":"boxsets","ItemId":"lib-box","Locations":["/config/collections"]}]`)
		case r.URL.Path == "/Items":
			body, ok := items[r.URL.Query().Get("ParentId")]
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = io.WriteString(w, body)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []call { mu.Lock(); defer mu.Unlock(); return append([]call{}, calls...) }
}

// refreshed lists the item ids refreshed, and "all" for a full refresh.
func refreshed(t *testing.T, cs []call) []string {
	t.Helper()
	var out []string
	for _, c := range cs {
		switch {
		case c.method == http.MethodPost && c.path == "/Library/Refresh":
			out = append(out, "all")
		case c.method == http.MethodPost && strings.HasPrefix(c.path, "/Items/") && strings.HasSuffix(c.path, "/Refresh"):
			q, _ := url.ParseQuery(c.query)
			if q.Get("Recursive") != "true" || q.Get("MetadataRefreshMode") != "Default" || q.Get("ReplaceAllMetadata") != "false" || q.Get("ReplaceAllImages") != "false" {
				t.Fatalf("item refresh query %q", c.query)
			}
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(c.path, "/Items/"), "/Refresh"))
		}
	}
	return out
}

func jellyfinServer(t *testing.T, srvURL string) (domain.MediaServer, *Linker) {
	t.Helper()
	w := newWorld(t)
	m, err := Add(context.Background(), w.s, w.v, Input{Name: "Jellyfin", Kind: "jellyfin", URL: srvURL, Token: tok}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	return m, &Linker{Store: w.s, Vault: w.v, Delay: time.Hour}
}

// A new episode refreshes its show, a new movie file its movie, and a
// brand-new show folder (no title yet) only the library that holds it, never
// every library. Each item once per batch, after the path report.
func TestJellyfinRefreshesTheTitle(t *testing.T) {
	srv, calls := fakeJellyfin(t, map[string]string{
		"lib-tv": `{"Items":[{"Id":"sh-1","Path":"/media/tvshows/Pointless"},{"Id":"sh-2","Path":"/media/uk-shows/Grand Day Out"},{"Id":"sh-3","Path":"/media/tvshows/Point"}]}`,
		"lib-mv": `{"Items":[{"Id":"mv-1","Path":"/media/movies/Arrival (2016)/Arrival (2016).mkv"},{"Id":"mv-2","Path":"/media/movies/Heat (1995)/Heat.mkv"}]}`,
	})
	m, l := jellyfinServer(t, srv.URL)
	err := l.Tell(context.Background(), m, []Update{
		{Path: "/media/tvshows/Pointless", Change: Created},
		{Path: "/media/uk-shows/Grand Day Out", Change: Created},
		{Path: "/media/movies/Arrival (2016)", Change: Modified},
		{Path: "/media/tvshows/Brand New Show", Change: Created},
		{Path: "/media/tvshows/Pointless", Change: subtitleWritten},
	})
	if err != nil {
		t.Fatal(err)
	}
	cs := calls()
	if cs[0].path != "/Library/Media/Updated" {
		t.Fatalf("path report not first: %+v", cs[0])
	}
	got := strings.Join(refreshed(t, cs), ",")
	if got != "sh-1,sh-2,mv-1,lib-tv" {
		t.Fatalf("refreshed %s, want sh-1,sh-2,mv-1,lib-tv", got)
	}
	// Each library is listed once for the batch.
	n := 0
	for _, c := range cs {
		if c.path == "/Items" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("listed libraries %d times, want 2", n)
	}
}

// A folder two libraries share is refreshed in both of them.
func TestJellyfinRefreshSharedFolder(t *testing.T) {
	srv, calls := fakeJellyfin(t, map[string]string{
		"lib-mv":  `{"Items":[{"Id":"mv-1","Path":"/media/shared/Up (2009)/Up.mkv"}]}`,
		"lib-fam": `{"Items":[{"Id":"fam-1","Path":"/media/shared/Up (2009)/Up.mkv"}]}`,
	})
	m, l := jellyfinServer(t, srv.URL)
	if err := l.Tell(context.Background(), m, []Update{{Path: "/media/shared/Up (2009)", Change: Modified}}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(refreshed(t, calls()), ","); got != "mv-1,fam-1" {
		t.Fatalf("refreshed %s, want mv-1,fam-1", got)
	}
}

// A delete refreshes the library, so Jellyfin drops what is gone.
func TestJellyfinRefreshDeleteRefreshesLibrary(t *testing.T) {
	srv, calls := fakeJellyfin(t, map[string]string{"lib-mv": `{"Items":[{"Id":"mv-1","Path":"/media/movies/Arrival (2016)/a.mkv"}]}`})
	m, l := jellyfinServer(t, srv.URL)
	if err := l.Tell(context.Background(), m, []Update{{Path: "/media/movies/Arrival (2016)", Change: Deleted}}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(refreshed(t, calls()), ","); got != "lib-mv" {
		t.Fatalf("refreshed %s, want lib-mv", got)
	}
}

// Anything uncertain falls back to one full refresh, as before: a folder in
// no movie, TV or music library, a library that will not list its titles,
// or a server that will not list its libraries.
func TestJellyfinRefreshFallsBackToFull(t *testing.T) {
	t.Run("outside every library", func(t *testing.T) {
		srv, calls := fakeJellyfin(t, map[string]string{"lib-tv": `{"Items":[]}`})
		m, l := jellyfinServer(t, srv.URL)
		if err := l.Tell(context.Background(), m, []Update{{Path: "/media/tvshows/A", Change: Created}, {Path: "/elsewhere/B", Change: Created}}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(refreshed(t, calls()), ","); got != "all" {
			t.Fatalf("refreshed %s, want all", got)
		}
	})
	t.Run("a library's own folder", func(t *testing.T) {
		srv, calls := fakeJellyfin(t, nil)
		m, l := jellyfinServer(t, srv.URL)
		if err := l.Tell(context.Background(), m, []Update{{Path: "/media/movies", Change: Created}}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(refreshed(t, calls()), ","); got != "all" {
			t.Fatalf("refreshed %s, want all", got)
		}
	})
	t.Run("titles not listed", func(t *testing.T) {
		srv, calls := fakeJellyfin(t, nil) // /Items answers 500
		m, l := jellyfinServer(t, srv.URL)
		if err := l.Tell(context.Background(), m, []Update{{Path: "/media/movies/Heat (1995)", Change: Created}}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(refreshed(t, calls()), ","); got != "all" {
			t.Fatalf("refreshed %s, want all", got)
		}
	})
	t.Run("libraries not listed", func(t *testing.T) {
		w := newWorld(t)
		srv, calls := fakeServer(t, "jellyfin", "") // no /Library/VirtualFolders
		m, err := Add(context.Background(), w.s, w.v, Input{Name: "Jellyfin", Kind: "jellyfin", URL: srv.URL, Token: tok}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if err := (&Linker{Store: w.s, Vault: w.v}).Tell(context.Background(), m, []Update{{Path: w.folder(), Change: Created}}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(refreshed(t, calls()), ","); got != "all" {
			t.Fatalf("refreshed %s, want all", got)
		}
	})
}

// Emby keeps the path report alone.
func TestEmbyGetsNoRefresh(t *testing.T) {
	w := newWorld(t)
	srv, calls := fakeServer(t, "emby", "")
	m, err := Add(context.Background(), w.s, w.v, Input{Name: "Emby", Kind: "emby", URL: srv.URL, Token: tok}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&Linker{Store: w.s, Vault: w.v}).Tell(context.Background(), m, []Update{{Path: w.folder(), Change: Created}}); err != nil {
		t.Fatal(err)
	}
	if cs := calls(); len(cs) != 1 || cs[0].path != "/Library/Media/Updated" {
		t.Fatalf("calls %+v", cs)
	}
}

func TestUnder(t *testing.T) {
	for _, c := range []struct {
		p, dir string
		want   bool
	}{
		{"/media/tv/Show", "/media/tv", true},
		{"/media/tv/Show", "/media/tv/", true},
		{"/media/tvshows/Show", "/media/tv", false},
		{"/media/tv", "/media/tv", false},
		{`D:\TV\Show`, `D:\TV`, true},
		{"/x", "", false},
		{"/x", "/", false},
	} {
		if got := under(c.p, c.dir); got != c.want {
			t.Errorf("under(%q, %q) = %v, want %v", c.p, c.dir, got, c.want)
		}
	}
}
