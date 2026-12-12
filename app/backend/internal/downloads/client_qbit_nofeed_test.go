package downloads

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const noFeedHash = "c7c04066c7c04066c7c04066c7c04066c7c04066"

// noFeedQbit stands in for Decypharr and zurg: the list and the files, no
// change feed, and a single file inside a folder under its bare name.
type noFeedQbit struct {
	feed, list int
	listDown   bool
	gone       bool
}

func (f *noFeedQbit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/v2/sync/maindata":
		f.feed++
		http.NotFound(w, r)
	case "/api/v2/torrents/info":
		f.list++
		switch {
		case f.listDown:
			http.NotFound(w, r)
		case f.gone:
			_, _ = w.Write([]byte(`[]`))
		default:
			fmt.Fprintf(w, `[{"hash":%q,"name":"Show.S01E01.WEB-GRP","category":"holyarrs","state":"pausedUP","progress":1,"size":10,`+
				`"save_path":"/data/holyarrs","content_path":"/data/holyarrs/Show.S01E01.WEB-GRP"}]`, noFeedHash)
		}
	case "/api/v2/torrents/files":
		_, _ = w.Write([]byte(`[{"name":"Show.S01E01.WEB-GRP.mkv","size":10,"progress":1}]`))
	default:
		http.NotFound(w, r)
	}
}

func noFeedClient(t *testing.T, f *noFeedQbit) *Qbittorrent {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return NewQbittorrent(srv.URL, srv.Client())
}

func TestQbitWithoutAChangeFeedReadsTheList(t *testing.T) {
	f := &noFeedQbit{}
	q := noFeedClient(t, f)
	var c Cursors
	for i := 0; i < 2; i++ {
		p, err := c.Poll(context.Background(), 1, 1, q)
		if err != nil {
			t.Fatalf("poll %d: %v", i, err)
		}
		if len(p.Jobs) != 1 || p.Jobs[0].ID != noFeedHash || p.Jobs[0].State != StateFinished || p.SharedSession {
			t.Fatalf("poll %d: %+v", i, p)
		}
	}
	if f.feed != 1 || f.list != 2 {
		t.Errorf("asked the feed %d times and the list %d times, want 1 and 2", f.feed, f.list)
	}
	f.gone = true
	p, err := c.Poll(context.Background(), 1, 1, q)
	if err != nil || len(p.Jobs) != 0 {
		t.Fatalf("after removal: %d jobs, %v", len(p.Jobs), err)
	}
}

// A proxy whose app is down answers 404 to everything: that must not switch a
// real qBittorrent off its change feed.
func TestQbitFeedIsKeptWhenTheListIsMissingToo(t *testing.T) {
	f := &noFeedQbit{listDown: true}
	q := noFeedClient(t, f)
	for i := 0; i < 2; i++ {
		if _, err := q.SyncMain(context.Background(), 0); !errors.Is(err, ErrNotFound) {
			t.Fatalf("read %d: %v", i, err)
		}
	}
	if f.feed != 2 {
		t.Errorf("asked the feed %d times, want 2", f.feed)
	}
}

func TestQbitWithoutAChangeFeedFindsTheFileInItsFolder(t *testing.T) {
	q := noFeedClient(t, &noFeedQbit{})
	// Before any background read, as right after a restart.
	j, err := q.Get(context.Background(), noFeedHash)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if want := "Show.S01E01.WEB-GRP/Show.S01E01.WEB-GRP.mkv"; len(j.Files) != 1 || j.Files[0].Name != want {
		t.Fatalf("files %q, want %q", fileNames(j.Files), want)
	}
}

func TestQbitWithoutAChangeFeedStillHasAStatus(t *testing.T) {
	st, err := noFeedClient(t, &noFeedQbit{}).Status(context.Background())
	if err != nil || !st.Paused {
		t.Fatalf("status %+v, %v", st, err)
	}
}

// Real qBittorrent has the feed, so a bare name beside a differently named
// content path is left alone, such as an unfinished file with its ".!qB" end.
func TestQbitWithAChangeFeedKeepsBareNames(t *testing.T) {
	feed := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/sync/maindata":
			feed++
			_, _ = w.Write([]byte(`{"rid":1,"full_update":true,"torrents":{}}`))
		case "/api/v2/torrents/info":
			fmt.Fprintf(w, `[{"hash":%q,"save_path":"/d","content_path":"/d/a.mkv.!qB"}]`, noFeedHash)
		case "/api/v2/torrents/files":
			_, _ = w.Write([]byte(`[{"name":"a.mkv"}]`))
		}
	}))
	defer srv.Close()
	q := NewQbittorrent(srv.URL, srv.Client())
	for i := 0; i < 2; i++ {
		j, err := q.Get(context.Background(), noFeedHash)
		if err != nil || len(j.Files) != 1 || j.Files[0].Name != "a.mkv" {
			t.Fatalf("files %q, %v", fileNames(j.Files), err)
		}
	}
	// A second full read would reset the background reader's cursor.
	if feed != 1 {
		t.Errorf("asked the feed %d times, want 1", feed)
	}
}
