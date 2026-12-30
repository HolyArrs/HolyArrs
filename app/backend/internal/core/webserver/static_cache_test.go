package webserver

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func firstBuiltAsset(t testing.TB, ext string, wantBr bool) string {
	t.Helper()
	var found string
	_ = fs.WalkDir(Files, "_app/immutable", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || found != "" {
			return nil
		}
		if wantBr {
			if strings.HasSuffix(p, ext+".br") {
				found = strings.TrimSuffix(p, ".br")
			}
			return nil
		}
		if strings.HasSuffix(p, ext) {
			found = p
		}
		return nil
	})
	if found == "" {
		t.Fatalf("no built %s asset (br=%v) found", ext, wantBr)
	}
	return found
}

func TestStaticCachePageAndImageHosts(t *testing.T) {
	origHosts := ImageHosts
	t.Cleanup(func() { ImageHosts = origHosts })

	w1 := httptest.NewRecorder()
	Page(w1, httptest.NewRequest(http.MethodGet, "/", nil))
	if w1.Code != http.StatusOK {
		t.Fatalf("first page: %d", w1.Code)
	}
	etag1 := w1.Header().Get("ETag")
	csp1 := w1.Header().Get("Content-Security-Policy")
	if etag1 == "" || !strings.Contains(csp1, "script-src 'self'") {
		t.Fatalf("missing ETag/CSP: etag=%q csp=%q", etag1, csp1)
	}

	// Second request with If-None-Match gets 304 and identical CSP.
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.Header.Set("If-None-Match", etag1)
	w2 := httptest.NewRecorder()
	Page(w2, r2)
	if w2.Code != http.StatusNotModified || w2.Header().Get("Content-Security-Policy") != csp1 {
		t.Fatalf("304 check: code=%d csp=%q", w2.Code, w2.Header().Get("Content-Security-Policy"))
	}

	// Runtime ImageHosts change must immediately update CSP without stale cache hit.
	ImageHosts = origHosts + " https://custom-images.example"
	w3 := httptest.NewRecorder()
	Page(w3, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(w3.Header().Get("Content-Security-Policy"), "https://custom-images.example") {
		t.Fatalf("CSP did not reflect ImageHosts change: %q", w3.Header().Get("Content-Security-Policy"))
	}

	// URL base variant caches independently.
	h := UnderURLBase("/holyarrs", Handler())
	w4 := httptest.NewRecorder()
	h.ServeHTTP(w4, httptest.NewRequest(http.MethodGet, "/holyarrs/library", nil))
	if w4.Code != http.StatusOK || !strings.Contains(w4.Body.String(), `base: "/holyarrs"`) {
		t.Fatalf("urlbase page: %d", w4.Code)
	}
	etag4 := w4.Header().Get("ETag")
	r5 := httptest.NewRequest(http.MethodGet, "/holyarrs/library", nil)
	r5.Header.Set("If-None-Match", etag4)
	w5 := httptest.NewRecorder()
	h.ServeHTTP(w5, r5)
	if w5.Code != http.StatusNotModified {
		t.Fatalf("urlbase 304: %d", w5.Code)
	}
}

func TestStaticCacheLoginSeedDynamic(t *testing.T) {
	orig := loginSeed.Load()
	t.Cleanup(func() { loginSeed.Store(orig) })

	var n atomic.Int32
	SetLoginSeed(func(*http.Request) []byte {
		if n.Add(1) == 1 {
			return []byte(`{"mode":"one"}`)
		}
		return []byte(`{"mode":"two"}`)
	})
	w1 := httptest.NewRecorder()
	Page(w1, httptest.NewRequest(http.MethodGet, "/login", nil))
	w2 := httptest.NewRecorder()
	Page(w2, httptest.NewRequest(http.MethodGet, "/login", nil))
	if w1.Body.String() == w2.Body.String() || w1.Header().Get("ETag") == w2.Header().Get("ETag") {
		t.Fatal("/login seed response or ETag was wrongly cached")
	}
}

func TestStaticCacheBrotliAndURLBaseAssetsConcurrent(t *testing.T) {
	cssAsset := firstBuiltAsset(t, ".css", false)
	jsBr := firstBuiltAsset(t, ".js", true)
	h := UnderURLBase("/holyarrs", Handler())

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				w := httptest.NewRecorder()
				Page(w, httptest.NewRequest(http.MethodGet, "/", nil))
				if w.Code != http.StatusOK {
					t.Errorf("page status %d", w.Code)
				}
				wCSS := httptest.NewRecorder()
				h.ServeHTTP(wCSS, httptest.NewRequest(http.MethodGet, "/holyarrs/"+cssAsset, nil))
				if wCSS.Code != http.StatusOK || wCSS.Header().Get("ETag") == "" {
					t.Errorf("css status=%d etag=%q", wCSS.Code, wCSS.Header().Get("ETag"))
				}
				rBr := httptest.NewRequest(http.MethodGet, "/"+jsBr, nil)
				rBr.Header.Set("Accept-Encoding", "br")
				wBr := httptest.NewRecorder()
				if !ServeBrotli(wBr, rBr, Files, jsBr) || wBr.Code != http.StatusOK {
					t.Errorf("brotli status=%d", wBr.Code)
				}
			}
		}()
	}
	wg.Wait()
}

func BenchmarkPage(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	b.Run("Cached", func(b *testing.B) {
		for range b.N {
			w := httptest.NewRecorder()
			Page(w, req)
		}
	})
	b.Run("Uncached", func(b *testing.B) {
		for range b.N {
			raw, err := fs.ReadFile(Files, "index.html")
			if err != nil {
				b.Fatal(err)
			}
			raw = WithBase(raw, "")
			_ = CSP(raw)
			_ = etagBytes(raw)
		}
	})
}

func BenchmarkServeBrotli(b *testing.B) {
	jsBr := firstBuiltAsset(b, ".js", true)
	req := httptest.NewRequest(http.MethodGet, "/"+jsBr, nil)
	req.Header.Set("Accept-Encoding", "br")
	b.Run("Cached", func(b *testing.B) {
		for range b.N {
			w := httptest.NewRecorder()
			ServeBrotli(w, req, Files, jsBr)
		}
	})
	b.Run("Uncached", func(b *testing.B) {
		for range b.N {
			data, err := fs.ReadFile(Files, jsBr+".br")
			if err != nil {
				b.Fatal(err)
			}
			_ = etagBytes(data)
		}
	})
}

func BenchmarkURLBaseAsset(b *testing.B) {
	cssAsset := firstBuiltAsset(b, ".css", false)
	h := UnderURLBase("/holyarrs", Handler())
	req := httptest.NewRequest(http.MethodGet, "/holyarrs/"+cssAsset, nil)
	b.Run("Cached", func(b *testing.B) {
		for range b.N {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
		}
	})
	b.Run("Uncached", func(b *testing.B) {
		for range b.N {
			raw, err := fs.ReadFile(Files, cssAsset)
			if err != nil {
				b.Fatal(err)
			}
			out := WithBase(raw, "/holyarrs")
			_ = etagBytes(out)
		}
	})
}
