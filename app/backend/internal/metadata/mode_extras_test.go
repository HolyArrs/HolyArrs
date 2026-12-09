package metadata

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type extrasSink struct{ sent []string }

func (s *extrasSink) RoundTrip(r *http.Request) (*http.Response, error) {
	s.sent = append(s.sent, r.URL.Path)
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
}

// Your own keys with the extras on: the server is asked for the extras and
// for nothing else; with them off, for nothing at all (#1325).
func TestOwnKeysExtrasReachOnlyTheExtras(t *testing.T) {
	extras := []string{"/v1/installations", "/v1/lists/service-top", "/v1/wikidata/title/movie/603", "/v1/wikidata/person/6384", "/v1/wikidata/award-winners", "/v1/anime/map", "/v1/music/charts", "/v1/music/charts/rising", "/v1/music/new", "/v1/lists/music-trending", "/v1/music/lists/shelves"}
	others := []string{"/v1/tmdb/3/movie/603", "/v1/img/a.jpg", "/v1/music/artist-data", "/v1/music/cover/x", "/v1/wikidata/artist/x", "/v1/ratings/movie/603", "/v1/art/movie/603", "/v1/trailers/movie/603", "/v1/control", "/v1/search"}
	m := NewModes(func(string) string { return "" })
	if err := m.Set(ModeOwn); err != nil {
		t.Fatal(err)
	}
	sink := &extrasSink{}
	g := &Gate{Next: sink, Modes: m}
	ask := func(path string) error {
		req, _ := http.NewRequest(http.MethodGet, "https://api.holyarrs.com"+path, nil)
		resp, err := g.RoundTrip(req)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	for _, p := range append(slices.Clone(extras), others...) {
		if err := ask(p); !errors.Is(err, ErrSourceOff) {
			t.Fatalf("switch off, %s: %v", p, err)
		}
	}
	if err := m.SetExtras(true); err != nil {
		t.Fatal(err)
	}
	for _, p := range extras {
		if err := ask(p); err != nil {
			t.Fatalf("extra %s: %v", p, err)
		}
	}
	for _, p := range others {
		if err := ask(p); !errors.Is(err, ErrSourceOff) {
			t.Fatalf("not an extra, %s: %v", p, err)
		}
	}
	if !slices.Equal(sink.sent, extras) {
		t.Fatalf("sent %v", sink.sent)
	}
	// Off stays off whatever the switch says.
	_ = m.Set(ModeOff)
	if err := ask("/v1/anime/map"); !errors.Is(err, ErrSourceOff) {
		t.Fatalf("off: %v", err)
	}
}

func TestOwnKeysExtrasSources(t *testing.T) {
	none := func(string) bool { return false }
	for _, id := range []string{"streaming", "wiki", "anime", "charts"} {
		if SourceOn(id, ModeOwn, none) || !SourceOn(id, ModeOwn, none, true) || SourceOn(id, ModeOff, none, true) {
			t.Fatalf("%s", id)
		}
	}
	if slices.Contains(ModeHosts(ModeOwn, none), "api.holyarrs.com") || !slices.Contains(ModeHosts(ModeOwn, none, true), "api.holyarrs.com") {
		t.Fatal("hosts")
	}
}

func TestOwnKeysExtrasDockerSetting(t *testing.T) {
	for raw, want := range map[string]bool{"own+extras": true, "Own Keys + Extras": true, "own": false, "full": false} {
		m := NewModes(func(k string) string {
			if k == EnvMode {
				return raw
			}
			return ""
		})
		if m.BadValue() != "" || !m.Locked() || m.Extras() != want {
			t.Fatalf("%q: bad %q extras %v", raw, m.BadValue(), m.Extras())
		}
		if err := m.SetExtras(!want); !errors.Is(err, ErrModeLocked) {
			t.Fatalf("%q: locked: %v", raw, err)
		}
	}
}

// The real calls, through the Service and the Gate: with the extras on,
// Top 10s, Wikipedia facts and anime maps answer; TMDB, search and pictures
// are never sent; "Count this install" off still rides along (#1325).
func TestOwnKeysExtrasThroughTheService(t *testing.T) {
	var got []string
	var countOff []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path)
		countOff = append(countOff, r.Header.Get(CountryCountHeader))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/lists/service-top":
			_, _ = io.WriteString(w, `{"region":"US","services":[{"service":"netflix","name":"Netflix","source":"streaming-availability","items":[{"rank":1,"tmdb_id":603,"kind":"movie","title":"The Matrix"}]}]}`)
		case strings.HasPrefix(r.URL.Path, "/v1/wikidata/title/"):
			_, _ = io.WriteString(w, `{"qid":"Q83495","tallies":[{"family":"oscar","wins":4,"nominations":4}],"awards":[]}`)
		case r.URL.Path == "/v1/anime/map":
			_, _ = io.WriteString(w, `{"entries":[{"tmdb":1429,"anilist":16498}],"titles":[]}`)
		default:
			http.Error(w, "no", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	m := NewModes(func(string) string { return "" })
	_ = m.Set(ModeOwn)
	g := &Gate{Next: srv.Client().Transport, Modes: m}
	g.SetCountryCount(false)
	s, err := NewService(ServiceOptions{URL: srv.URL, HTTP: &http.Client{Transport: g}, AllowLocal: true,
		Access: func(context.Context) (string, error) { return "fixture-installation", nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.ServiceTop(ctx, "US"); !SourceOff(err) {
		t.Fatalf("switch off: %v", err)
	}
	_ = m.SetExtras(true)
	top, err := s.ServiceTop(ctx, "US")
	if err != nil || len(top.Services) != 1 || top.Services[0].Items[0].TMDBID != 603 {
		t.Fatalf("top 10: %+v %v", top, err)
	}
	if w, err := s.WikiTitle(ctx, "movie", "603"); err != nil || w.QID != "Q83495" {
		t.Fatalf("wiki: %+v %v", w, err)
	}
	if a, err := s.AnimeMap(ctx, "tmdb_tv", "1429"); err != nil || len(a.Entries) != 1 {
		t.Fatalf("anime: %+v %v", a, err)
	}
	_, _ = s.search(ctx, "tmdb", "movie", "matrix", 1, 10) // must not be sent (checked below)
	_, _ = s.Control(ctx)
	if !slices.Equal(got, []string{"/v1/lists/service-top", "/v1/wikidata/title/movie/603", "/v1/anime/map"}) {
		t.Fatalf("sent %v", got)
	}
	for _, h := range countOff {
		if h != "off" {
			t.Fatalf("count header %q", h)
		}
	}
}

func TestOwnKeysExtrasNoClimbing(t *testing.T) {
	m := NewModes(func(string) string { return "" })
	_ = m.Set(ModeOwn)
	_ = m.SetExtras(true)
	g := &Gate{Next: &extrasSink{}, Modes: m}
	for _, u := range []string{"/v1/anime/map/../tmdb/3/movie/1", "/v1/wikidata/title/..%2f..%2ftmdb", "/v1/lists/service-top/../../v1/search"} {
		req, _ := http.NewRequest(http.MethodGet, "https://api.holyarrs.com"+u, nil)
		if _, err := g.RoundTrip(req); !SourceOff(err) {
			t.Fatalf("%s: %v", u, err)
		}
	}
}
