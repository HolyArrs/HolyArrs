package discover

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	engine "github.com/HolyArrs/holyarrs/app/backend/internal/suggest"
)

// noImages lists no images and counts every outside call.
type noImages struct {
	*metadata.Static
	calls atomic.Int32
}

func (n *noImages) CardImages(context.Context, string, string, string) (metadata.CardImages, error) {
	n.calls.Add(1)
	return metadata.CardImages{}, nil
}

// Wide card art: picked once per title and language, kept in card_art,
// read on page answers without going outside, and not fetched again while fresh.
func TestCardArtCached(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	f := &noImages{Static: metadata.Lab()}
	c := &CardArt{Store: func() *database.Store { return s }, Metadata: func() metadata.Provider { return f }, Gap: time.Millisecond}
	ctx := context.Background()
	pool := &engine.Pool{Rows: []engine.Row{{Items: []engine.Item{{Kind: "movie", TMDBID: "7", Backdrop: "b.jpg"}, {Kind: "artist", TMDBID: "9"}}}}}
	wait := func() {
		for i := 0; i < 500; i++ {
			if !c.Running() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("card art filler did not finish")
	}
	c.QueuePool(ctx, pool)
	wait()
	if c.Fetched() != 1 {
		t.Fatalf("one image list call expected, got %d", c.Fetched())
	}
	c.QueuePool(ctx, pool)
	wait()
	if c.Fetched() != 1 {
		t.Fatalf("a fresh pick was fetched again: %d calls", c.Fetched())
	}
	before := f.calls.Load()
	items := []ItemView{{DiscoverItem: metadata.DiscoverItem{Kind: "movie", TMDBID: "7"}}}
	c.Fill(httptest.NewRequest("GET", "/x", nil), items)
	if f.calls.Load() != before {
		t.Fatal("filling a page answer went outside")
	}
	// The fake lists no images: the pick keeps the known backdrop (name variant).
	if items[0].Art != "b.jpg" || items[0].Logo != "" || items[0].HasTitle {
		t.Fatalf("pick: %+v", items[0].CardArt)
	}
}

type langImages struct {
	*metadata.Static
	mu    sync.Mutex
	langs []string
}

func (l *langImages) CardImages(_ context.Context, _, _, lang string) (metadata.CardImages, error) {
	l.mu.Lock()
	l.langs = append(l.langs, lang)
	l.mu.Unlock()
	en, zh := "en", "zh"
	cn := "CN"
	return metadata.CardImages{
		Backdrops: []metadata.CardImage{{Path: "https://image.tmdb.org/t/p/w780/clean.jpg"}},
		Logos: []metadata.CardImage{
			{Path: "https://image.tmdb.org/t/p/w500/en.png", Lang: &en, Vote: 5},
			{Path: "https://image.tmdb.org/t/p/w500/zh.png", Lang: &zh, Country: &cn, Vote: 3},
		},
	}, nil
}

// Library and Lookup must still queue the requested language when only the
// English fallback row exists in card_art.
func TestCardArtQueuesMissingLanguageWhenEnglishCached(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	f := &langImages{Static: metadata.Lab()}
	c := &CardArt{Store: func() *database.Store { return s }, Metadata: func() metadata.Provider { return f }, Gap: time.Millisecond}
	wait := func() {
		for i := 0; i < 500; i++ {
			if !c.Running() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("card art filler did not finish")
	}

	// Pre-populate English picks for movie 7 (Library) and movie 8 (Lookup).
	ctx := context.Background()
	enReq := httptest.NewRequest(http.MethodGet, "/", nil)
	c.Lookup(enReq, "movie", map[string]string{"7": "b7.jpg", "8": "b8.jpg"})
	wait()

	zhReq := httptest.NewRequest(http.MethodGet, "/", nil)
	zhReq.Header.Set("X-HolyArrs-Language", "zh-cn")

	// Library serves the English fallback immediately and queues zh-cn.
	titles := []mediafiles.Title{{Kind: "movie", SourceIDs: map[string]string{"tmdb": "7"}, Backdrop: "b7.jpg"}}
	firstLib := c.Library(zhReq, titles)
	if firstLib["movie:7"].Logo != "https://image.tmdb.org/t/p/w500/en.png" {
		t.Fatalf("first Library pick %+v, want English fallback", firstLib["movie:7"])
	}
	wait()
	secondLib := c.Library(zhReq, titles)
	if secondLib["movie:7"].Logo != "https://image.tmdb.org/t/p/w500/zh.png" {
		t.Fatalf("second Library pick %+v, want zh-cn logo", secondLib["movie:7"])
	}

	// Lookup also queues zh-cn when only English is cached.
	firstLookup := c.Lookup(zhReq, "movie", map[string]string{"8": "b8.jpg"})
	if firstLookup["8"].Logo != "https://image.tmdb.org/t/p/w500/en.png" {
		t.Fatalf("first Lookup pick %+v, want English fallback", firstLookup["8"])
	}
	wait()
	secondLookup := c.Lookup(zhReq, "movie", map[string]string{"8": "b8.jpg"})
	if secondLookup["8"].Logo != "https://image.tmdb.org/t/p/w500/zh.png" {
		t.Fatalf("second Lookup pick %+v, want zh-cn logo", secondLookup["8"])
	}
	if _, err := s.Read().QueryContext(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
}
