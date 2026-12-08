package metadata

import (
	"errors"
	"io"
	"net/http"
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
	extras := []string{"/v1/installations", "/v1/lists/service-top", "/v1/wikidata/title/movie/603", "/v1/wikidata/person/6384", "/v1/wikidata/award-winners", "/v1/anime/map"}
	others := []string{"/v1/tmdb/3/movie/603", "/v1/img/a.jpg", "/v1/music/charts", "/v1/lists/music-trending", "/v1/wikidata/artist/x", "/v1/ratings/movie/603", "/v1/art/movie/603", "/v1/trailers/movie/603", "/v1/control", "/v1/search"}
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
	for _, id := range []string{"streaming", "wiki", "anime"} {
		if SourceOn(id, ModeOwn, none) || !SourceOn(id, ModeOwn, none, true) || SourceOn(id, ModeOff, none, true) {
			t.Fatalf("%s", id)
		}
	}
	if SourceOn("charts", ModeOwn, none, true) {
		t.Fatal("music charts are not an extra")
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
