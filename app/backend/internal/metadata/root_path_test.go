package metadata

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type rootRT func(*http.Request) (*http.Response, error)

func (f rootRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(code int) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}
}

// server answers like the metadata server: alias says whether /metadata/ exists.
func fakeServer(alias bool, code int, seen *[]string) rootRT {
	return func(r *http.Request) (*http.Response, error) {
		*seen = append(*seen, r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/metadata/") && !alias {
			return answer(404), nil
		}
		return answer(code), nil
	}
}

func get(t *testing.T, p *RootPath, path string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", DefaultServiceURL+path, nil)
	resp, err := p.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestRootPathUsesMetadataWhenServerHasIt(t *testing.T) {
	var seen []string
	p := &RootPath{Next: fakeServer(true, 200, &seen)}
	get(t, p, "/v1/movies/tmdb/42")
	if len(seen) != 1 || seen[0] != "/metadata/movies/tmdb/42" {
		t.Fatalf("seen %v", seen)
	}
}

func TestRootPathFallsBackOn404AndRemembers(t *testing.T) {
	var seen []string
	now := time.Unix(0, 0)
	p := &RootPath{Next: fakeServer(false, 200, &seen), Now: func() time.Time { return now }}
	if r := get(t, p, "/v1/control"); r.StatusCode != 200 {
		t.Fatalf("status %d", r.StatusCode)
	}
	get(t, p, "/v1/control")
	if strings.Join(seen, ",") != "/metadata/control,/v1/control,/v1/control" {
		t.Fatalf("seen %v", seen)
	}
	now = now.Add(rootPathRecheck + time.Second)
	seen = nil
	get(t, p, "/v1/control")
	if len(seen) != 2 || seen[0] != "/metadata/control" {
		t.Fatalf("after recheck seen %v", seen)
	}
}

// Once /metadata/ is known to work, a real 404 is passed on, not retried.
func TestRootPathRealNotFoundNotRetried(t *testing.T) {
	var seen []string
	alias := true
	p := &RootPath{Next: rootRT(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.URL.Path)
		if alias {
			alias = false
			return answer(200), nil
		}
		return answer(404), nil
	})}
	get(t, p, "/v1/a")
	if r := get(t, p, "/v1/missing"); r.StatusCode != 404 || len(seen) != 2 {
		t.Fatalf("status %d seen %v", r.StatusCode, seen)
	}
}

func TestRootPathNoFallbackOnAuthOrLimit(t *testing.T) {
	for _, code := range []int{401, 403, 429} {
		var seen []string
		p := &RootPath{Next: fakeServer(true, code, &seen)}
		if r := get(t, p, "/v1/x"); r.StatusCode != code || len(seen) != 1 {
			t.Fatalf("%d: status %d seen %v", code, r.StatusCode, seen)
		}
	}
}

func TestRootPathFallsBackOnNetworkError(t *testing.T) {
	var seen []string
	p := &RootPath{Next: rootRT(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/metadata/") {
			return nil, errors.New("reset")
		}
		return answer(200), nil
	})}
	if r := get(t, p, "/v1/x"); r.StatusCode != 200 || len(seen) != 2 {
		t.Fatalf("seen %v", seen)
	}
}

// Other hosts, other paths and calls with a body go through untouched.
func TestRootPathLeavesOthersAlone(t *testing.T) {
	var seen []string
	p := &RootPath{Next: fakeServer(true, 200, &seen)}
	for _, u := range []string{"https://example.com/v1/x", DefaultServiceURL + "/healthz", DefaultServiceURL + "/addons/x"} {
		req, _ := http.NewRequest("GET", u, nil)
		_, _ = p.RoundTrip(req)
	}
	req, _ := http.NewRequest("POST", DefaultServiceURL+"/v1/installations", strings.NewReader("{}"))
	_, _ = p.RoundTrip(req)
	if strings.Join(seen, ",") != "/v1/x,/healthz,/addons/x,/v1/installations" {
		t.Fatalf("seen %v", seen)
	}
}
