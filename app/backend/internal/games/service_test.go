package games

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// memSecrets keeps the two keys in memory.
type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (m *memSecrets) SetSetting(_ context.Context, grp, key, plain string, _ database.Actor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[grp+"/"+key] = plain
	return nil
}

func (m *memSecrets) Setting(_ context.Context, grp, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.m[grp+"/"+key], nil
}

type fakeSearch struct {
	asked   []sources.GameQuery
	results []sources.GameResult
}

func (f *fakeSearch) SearchGames(_ context.Context, q sources.GameQuery) (sources.GameAnswer, error) {
	f.asked = append(f.asked, q)
	return sources.GameAnswer{Results: f.results, Asked: 1, Answered: 1}, nil
}

// fakeSender is a Downloader whose one job is what the test says.
type fakeSender struct {
	d        domain.Downloader
	sent     []domain.Release
	category string
	job      downloads.Job
	jobErr   error
	content  string
}

func (f *fakeSender) SendLoose(_ context.Context, rel domain.Release, category string, _ map[string]bool) (domain.Downloader, string, error) {
	f.sent, f.category = append(f.sent, rel), category
	return f.d, "hash" + string(rune('a'+len(f.sent))), nil
}

func (f *fakeSender) LooseJob(_ context.Context, _ int64, _ string) (domain.Downloader, downloads.Job, error) {
	return f.d, f.job, f.jobErr
}

func (f *fakeSender) LooseContent(_ domain.Downloader, _ downloads.Job) (string, bool) {
	return f.content, f.content != ""
}

type rig struct {
	s      *Service
	search *fakeSearch
	sender *fakeSender
	folder string
	srcID  int64
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rawg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/games/3504":
			_, _ = io.WriteString(w, `{"id":3504,"name":"Celeste","released":"2018-01-25","description_raw":"Climb.","platforms":[{"platform":{"name":"PC"}}]}`)
		case "/api/games/58175":
			_, _ = io.WriteString(w, `{"id":58175,"name":"God of War","released":"2018-04-20","platforms":[{"platform":{"name":"PlayStation 4"}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(rawg.Close)
	r := &rig{search: &fakeSearch{}, folder: t.TempDir()}
	var dl domain.Downloader
	err = st.Write(context.Background(), func(tx *sql.Tx) error {
		src := &domain.Source{Name: "Indexer", Protocol: "torrent", Format: "torznab", URL: "http://x", Kinds: []string{}, Categories: map[string][]int{},
			State: "enabled", Extra: map[string]string{}}
		if _, err := database.Insert(tx, "sources", src, domain.System); err != nil {
			return err
		}
		r.srcID = src.ID
		dl = domain.Downloader{Name: "qBittorrent", Adapter: "qbittorrent", Protocol: "torrent", URL: "http://q", Category: "holyarrs", Priority: 1,
			PathMap: []domain.PathMap{}, AfterImport: "leave", State: "ok"}
		_, err := database.Insert(tx, "downloaders", &dl, domain.System)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r.sender = &fakeSender{d: dl}
	r.s = &Service{Store: st, Secrets: &memSecrets{}, Lookup: &Lookup{HTTP: rawg.Client(), RAWG: rawg.URL + "/api"},
		Search: func() Searcher { return r.search }, Downloads: func() Sender { return r.sender }}
	in := DefaultSettings()
	in.Folder, in.RAWGKey, in.Category = r.folder, "rk", "games"
	got, err := r.s.SaveSettings(context.Background(), in, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if !got.RAWGKeySet || got.RAWGKey != "" || got.Lookup != "rawg" {
		t.Fatalf("settings answer %+v: the key is set and never shown", got)
	}
	return r
}

func (r *rig) results(names ...string) {
	r.search.results = nil
	for _, n := range names {
		seed := 40
		r.search.results = append(r.search.results, sources.GameResult{SourceID: r.srcID, SourceName: "Indexer", Name: n, LinkRef: "magnet:?xt=urn:btih:" + strings.Repeat("a", 40),
			Protocol: "torrent", Size: 1 << 30, Seeders: &seed})
	}
}

func TestAddSearchSendFollowPlace(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	g, err := r.s.Add(ctx, AddInput{Source: "rawg", SourceID: "3504", Platform: "pc"})
	if err != nil || g.Name != "Celeste" || g.Year != 2018 || g.State != StateWanted || !g.AutoSearch {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := r.s.Add(ctx, AddInput{Source: "rawg", SourceID: "3504", Platform: "pc"}); !errors.Is(err, ErrKept) {
		t.Fatalf("added twice: %v", err)
	}
	r.results("Celeste.Soundtrack.FLAC", "Celeste.v1.4.0.0-GROUP")
	out, err := r.s.SearchGame(ctx, g.ID, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.search.asked) != 1 || r.search.asked[0].Name != "Celeste" || r.search.asked[0].Categories[0] != 4000 {
		t.Fatalf("asked %+v", r.search.asked)
	}
	if out.Sent == nil || out.Sent.ReleaseName != "Celeste.v1.4.0.0-GROUP" || r.sender.category != "games" || len(out.Releases) != 2 {
		t.Fatalf("outcome %+v, category %q", out, r.sender.category)
	}
	if out.Releases[1].Refused == "" {
		t.Fatalf("the soundtrack was not refused: %+v", out.Releases[1])
	}
	v, _ := r.s.View(ctx, g.ID)
	if v.State != StateDownloading || len(v.Downloads) != 1 || v.Downloads[0].State != DLSent {
		t.Fatalf("after send %+v", v)
	}
	// A pick while it downloads is refused.
	if _, err := r.s.Pick(ctx, out.Releases[0].ID); err == nil {
		t.Fatal("picked while downloading")
	}

	r.sender.job = downloads.Job{ID: "x", State: downloads.StateDownloading, Progress: 0.5}
	if err := r.s.FollowPass(ctx); err != nil {
		t.Fatal(err)
	}
	v, _ = r.s.View(ctx, g.ID)
	if v.Downloads[0].State != DLDownloading || v.Downloads[0].Progress != 0.5 {
		t.Fatalf("while downloading %+v", v.Downloads[0])
	}

	done := filepath.Join(t.TempDir(), "Celeste.v1.4.0.0-GROUP")
	if err := os.MkdirAll(filepath.Join(done, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"setup.exe", "data/one.bin"} {
		if err := os.WriteFile(filepath.Join(done, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.sender.job = downloads.Job{ID: "x", State: downloads.StateFinished, Progress: 1, ContentPath: done}
	r.sender.content = done
	if err := r.s.FollowPass(ctx); err != nil {
		t.Fatal(err)
	}
	v, _ = r.s.View(ctx, g.ID)
	want := filepath.Join(r.folder, "PC", "Celeste (2018)")
	if v.State != StateHave || v.Folder != want || v.Downloads[0].State != DLPlaced {
		t.Fatalf("after placing %+v", v)
	}
	if b, err := os.ReadFile(filepath.Join(want, "data", "one.bin")); err != nil || string(b) != "data/one.bin" {
		t.Fatalf("placed file: %q %v", b, err)
	}
	// A game in the folder is not searched again.
	if err := r.s.SearchPass(ctx); err != nil || len(r.search.asked) != 1 {
		t.Fatalf("searched a game it has: %d %v", len(r.search.asked), err)
	}
	list, err := r.s.List(ctx)
	if err != nil || len(list) != 1 || list[0].Download == nil || list[0].PlatformLabel != "PC" {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestFailedDownloadLooksAgain(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	g, err := r.s.Add(ctx, AddInput{Source: "rawg", SourceID: "58175", Platform: "ps4"})
	if err != nil {
		t.Fatal(err)
	}
	r.results("God.of.War.PS4-DUPLEX", "God.of.War.PS4-OTHER")
	out, err := r.s.SearchGame(ctx, g.ID, false, true)
	if err != nil || out.Sent == nil {
		t.Fatalf("%+v %v", out, err)
	}
	first := out.Sent.ReleaseName
	r.sender.job = downloads.Job{ID: "x", State: downloads.StateFailed, Detail: "missing articles"}
	if err := r.s.FollowPass(ctx); err != nil {
		t.Fatal(err)
	}
	v, _ := r.s.View(ctx, g.ID)
	if v.State != StateWanted || v.Downloads[0].State != DLFailed || !strings.Contains(v.Note, "missing articles") {
		t.Fatalf("after failing %+v", v)
	}
	// The next search sends the other Release: the failed one is turned down.
	out, err = r.s.SearchGame(ctx, g.ID, false, true)
	if err != nil || out.Sent == nil || out.Sent.ReleaseName == first {
		t.Fatalf("second search %+v %v", out, err)
	}
}

func TestGoneJobFailsOnlyAfterAWhile(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	g, err := r.s.Add(ctx, AddInput{Source: "rawg", SourceID: "3504", Platform: "pc"})
	if err != nil {
		t.Fatal(err)
	}
	r.results("Celeste-GROUP")
	if out, err := r.s.SearchGame(ctx, g.ID, true, true); err != nil || out.Sent == nil {
		t.Fatalf("%+v %v", out, err)
	}
	r.sender.jobErr = downloads.ErrNotFound
	if err := r.s.FollowPass(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.s.View(ctx, g.ID); v.Downloads[0].State != DLSent {
		t.Fatalf("a job just sent was failed as gone: %+v", v.Downloads[0])
	}
}
