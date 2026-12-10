package hooks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A sandboxed page has an opaque origin, so every file it loads from its own
// token address is a cross-origin request: classic scripts, styles and
// pictures need CORP cross-origin, and fonts and module scripts (CORS
// requests, Origin: null) need Allow-Origin. The rest of the page headers
// stay as they were.
func TestPageFilesLoadFromTheSandbox(t *testing.T) {
	g := newRig(t, map[string][]string{"player": {"pages.add"}})
	stub(t, g.h.Reg.Broker, "player", Pages, func(j Job) Answer {
		var in struct{ Path string }
		_ = json.Unmarshal(j.Payload, &in)
		raw, _ := json.Marshal(FeedAnswer{Status: 200, Body: []byte("file " + in.Path)})
		return Answer{Data: raw}
	})
	if w := g.do(plug("player"), "PUT", "/api/v1/plugin-hooks/pages", `[{"id":"p","title":"P","file":"index.html"}]`); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	w := g.do(owner, "POST", "/api/v1/plugin-pages/player/p/open", "")
	var out struct{ URL string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	base := strings.TrimSuffix(out.URL, "index.html")
	if base == out.URL {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct {
		name, file, dest, mode, ctype string
	}{
		{"the page", "index.html", "iframe", "navigate", "text/html; charset=utf-8"},
		{"a script", "app.js", "script", "no-cors", "text/javascript; charset=utf-8"},
		{"a module script", "main.mjs", "script", "cors", "text/javascript; charset=utf-8"},
		{"a style sheet", "css/site.css", "style", "no-cors", "text/css; charset=utf-8"},
		{"a picture", "img/logo.png", "image", "no-cors", "image/png"},
		{"a font", "fonts/body.woff2", "font", "cors", "font/woff2"},
	} {
		r := httptest.NewRequest("GET", base+c.file, nil)
		// what the browser sends from the sandboxed (opaque origin) frame
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Sec-Fetch-Dest", c.dest)
		r.Header.Set("Sec-Fetch-Mode", c.mode)
		if c.mode == "cors" {
			r.Header.Set("Origin", "null")
		}
		rec := httptest.NewRecorder()
		g.mux.ServeHTTP(rec, r)
		h := rec.Header()
		if rec.Code != http.StatusOK || rec.Body.String() != "file "+c.file {
			t.Errorf("%s: %d %q", c.name, rec.Code, rec.Body)
			continue
		}
		for k, want := range map[string]string{
			"Cross-Origin-Resource-Policy": "cross-origin",
			"Access-Control-Allow-Origin":  "*",
			"Content-Type":                 c.ctype,
			"Content-Security-Policy":      PageCSP,
			"X-Content-Type-Options":       "nosniff",
			"Referrer-Policy":              "no-referrer",
			"Cache-Control":                "no-store",
		} {
			if got := h.Get(k); got != want {
				t.Errorf("%s: %s = %q, want %q", c.name, k, got, want)
			}
		}
		if h.Get("Access-Control-Allow-Credentials") != "" {
			t.Errorf("%s: credentials allowed", c.name)
		}
	}
	// The open headers never reach an answer without a live token.
	rec := httptest.NewRecorder()
	g.mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/plugin-page-files/nope/app.js", nil))
	if rec.Code == http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("no token: %d, Allow-Origin %q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
}
