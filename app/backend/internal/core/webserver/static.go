package webserver

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HolyArrs/holyarrs/app/frontend"
)

// LoginSeedMark is where index.html takes the sign-in page's first-frame data.
const LoginSeedMark = "<!--holyarrs-signin-seed-->"

// policy is the Content-Security-Policy of every answer. script-src gets the
// hashes of the page's own inline scripts (theme, app start).
const policy = "default-src 'self'; img-src 'self' %s data: blob:; " +
	"media-src 'self' https://*.googlevideo.com blob:; frame-src 'self' https://www.youtube-nocookie.com; " +
	"connect-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; worker-src 'self' blob:; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// Files is the built app, rooted at its folder.
var (
	Files        = frontend.Files
	defaultFiles = frontend.Files
)

// ImageHosts are the hosts the app loads pictures from besides itself: TMDB,
// YouTube thumbnails, Wikimedia Commons and TVmaze person photos. The
// browser tests replace it once at start with a stand-in TMDB.
var ImageHosts = "https://image.tmdb.org https://i.ytimg.com https://upload.wikimedia.org https://static.tvmaze.com"

type (
	pageCacheKey struct{ base, hosts string }
	cachedPage   struct {
		raw       []byte
		csp, etag string
	}
	baseAssetKey struct{ base, name string }
	cachedAsset  struct {
		body     []byte
		etag, ct string
	}
)

const (
	pageCacheMax      = 8
	brotliCacheMax    = 1024
	baseAssetCacheMax = 512
)

var (
	inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)
	newlines     = strings.NewReplacer("\r\n", "\n", "\r", "\n")
	loginSeed    atomic.Pointer[func(*http.Request) []byte]

	staticCacheMu  sync.RWMutex
	pageCache      = map[pageCacheKey]cachedPage{}
	brotliCache    = map[string]cachedAsset{}
	baseAssetCache = map[baseAssetKey]cachedAsset{}
)

func cachedPageEntry(base, hosts string) (cachedPage, bool) {
	if Files != defaultFiles {
		return cachedPage{}, false
	}
	k := pageCacheKey{base: base, hosts: hosts}
	staticCacheMu.RLock()
	e, ok := pageCache[k]
	staticCacheMu.RUnlock()
	if ok {
		return e, true
	}
	b, err := fs.ReadFile(Files, "index.html")
	if err != nil {
		return cachedPage{}, false
	}
	b = WithBase(b, base)
	e = cachedPage{raw: b, csp: CSP(b), etag: etagBytes(b)}
	staticCacheMu.Lock()
	if len(pageCache) >= pageCacheMax {
		clear(pageCache)
	}
	pageCache[k] = e
	staticCacheMu.Unlock()
	return e, true
}

func cachedBaseAsset(base, name, ext string) (cachedAsset, bool) {
	if Files == defaultFiles {
		k := baseAssetKey{base: base, name: name}
		staticCacheMu.RLock()
		e, ok := baseAssetCache[k]
		staticCacheMu.RUnlock()
		if ok {
			return e, true
		}
		b, err := fs.ReadFile(Files, name)
		if err != nil {
			return cachedAsset{}, false
		}
		ct := "text/javascript; charset=utf-8"
		if ext == ".css" {
			ct = "text/css; charset=utf-8"
		}
		out := WithBase(b, base)
		e = cachedAsset{body: out, etag: etagBytes(out), ct: ct}
		staticCacheMu.Lock()
		if len(baseAssetCache) >= baseAssetCacheMax {
			clear(baseAssetCache)
		}
		baseAssetCache[k] = e
		staticCacheMu.Unlock()
		return e, true
	}
	b, err := fs.ReadFile(Files, name)
	if err != nil {
		return cachedAsset{}, false
	}
	ct := "text/javascript; charset=utf-8"
	if ext == ".css" {
		ct = "text/css; charset=utf-8"
	}
	out := WithBase(b, base)
	return cachedAsset{body: out, etag: etagBytes(out), ct: ct}, true
}

// Handler serves the built app. Files under /_app/immutable/ change name
// whenever their content changes, so browsers may keep them; everything else
// is checked again each time. A page address that is not a file gets
// index.html so links work on reload.
func Handler() http.Handler {
	fsrv := http.FileServerFS(Files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(p, "/api/") || p == "/api" || p == "/live" {
			http.NotFound(w, r)
			return
		}
		if p == "/" || p == "/index.html" {
			Page(w, r)
			return
		}
		name := strings.TrimPrefix(p, "/")
		base := URLBaseFrom(r.Context())
		needPlain := base != "" && (path.Ext(p) == ".css" || path.Ext(p) == ".js")
		// Check name.br directly before falling back to fs.Stat(Files, name),
		// because packed.Open brotli-decompresses .br-only assets just to stat them.
		exists := false
		if !needPlain {
			if st, err := fs.Stat(Files, name+".br"); err == nil && !st.IsDir() {
				exists = true
			}
		}
		if !exists {
			if st, err := fs.Stat(Files, name); err == nil && !st.IsDir() {
				exists = true
			}
		}
		if exists {
			if strings.HasPrefix(p, "/_app/immutable/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			// Styles and scripts name fonts and chunks from the root, so they
			// need the base put in.
			if needPlain {
				a, ok := cachedBaseAsset(base, name, path.Ext(p))
				if !ok {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", a.ct)
				if NotModified(w, r, a.etag) {
					return
				}
				w.Header().Set("ETag", a.etag)
				_, _ = w.Write(a.body)
				return
			}
			if ServeBrotli(w, r, Files, name) {
				return
			}
			fsrv.ServeHTTP(w, r)
			return
		}
		if IsAsset(p) || path.Ext(p) != "" {
			http.NotFound(w, r)
			return
		}
		// Plugins became Add-ons (1.4.0): old bookmarks keep working. The browser keeps a #<id> across the redirect.
		if p == "/plugins" || strings.HasPrefix(p, "/plugins/") {
			// The URL base, if any, is put back by UnderURLBase.
			to := "/add-ons" + strings.TrimPrefix(p, "/plugins")
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, to, http.StatusPermanentRedirect)
			return
		}
		Page(w, r)
	})
}

// Page writes the app's index.html with its links under the request's URL
// base, so the app runs at /holyarrs behind a proxy.
func Page(w http.ResponseWriter, r *http.Request) {
	base := URLBaseFrom(r.Context())
	e, ok := cachedPageEntry(base, ImageHosts)
	if !ok {
		b, err := fs.ReadFile(Files, "index.html")
		if err != nil {
			http.Error(w, "the web app is missing from this build\n", http.StatusInternalServerError)
			return
		}
		b = WithBase(b, base)
		e = cachedPage{raw: b, csp: CSP(b), etag: etagBytes(b)}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", e.csp)
	b, changed := withLoginSeedFlag(e.raw, r)
	tag := e.etag
	if changed {
		tag = etagBytes(b)
	}
	if NotModified(w, r, tag) {
		return
	}
	w.Header().Set("ETag", tag)
	_, _ = w.Write(b)
}

// CSP is the policy, with script-src allowing the inline scripts of page.
func CSP(page []byte) string {
	src := "script-src 'self'"
	for _, m := range inlineScript.FindAllSubmatch(page, -1) {
		// Browsers hash the script after the HTML parser turns CR LF and lone
		// CR into LF, so a page built from a CRLF checkout still matches.
		sum := sha256.Sum256([]byte(newlines.Replace(string(m[1]))))
		src += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return strings.Replace(policy, "%s", ImageHosts, 1) + "; " + src
}

// WithBase puts base in front of the built app's own links: scripts, styles,
// icons, fonts and the router's base. base is a checked path (CleanURLBase),
// so it needs no escaping.
func WithBase(b []byte, base string) []byte {
	if base == "" {
		return b
	}
	s := string(b)
	for _, q := range []string{`"`, `url(`} {
		for _, p := range []string{"/_app/", "/brand/", "/favicon.ico"} {
			s = strings.ReplaceAll(s, q+p, q+base+p)
		}
	}
	s = strings.Replace(s, `base: ""`, `base: "`+base+`"`, 1)
	return []byte(s)
}

// IsAsset reports whether p names a static file of the app that anyone may
// load before signing in: scripts, styles, fonts and the logo. Silo's icon
// is one too: the sign-in page shows it on the Silo button, and Silo's
// rules allow only its own file, unchanged, so it cannot be drawn inline
// like the other servers' marks.
func IsAsset(p string) bool {
	return strings.HasPrefix(p, "/_app/") || strings.HasPrefix(p, "/brand/") || p == "/favicon.ico" || p == "/apps/silo.svg"
}

// SetLoginSeed sets what fills LoginSeedMark on /login: JSON that is already
// safe inside a script element, or nil for nothing.
func SetLoginSeed(f func(*http.Request) []byte) { loginSeed.Store(&f) }

func etagBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

// ServeBrotli sends the build-time brotli copy of name (name.br, written by
// the frontend build) when the browser accepts brotli and the copy exists.
// It reports whether it answered.
func ServeBrotli(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) bool {
	if r.Header.Get("Range") != "" || !AcceptsEncoding(r, "br") {
		return false
	}
	var a cachedAsset
	var hit bool
	if fsys == defaultFiles {
		staticCacheMu.RLock()
		a, hit = brotliCache[name]
		staticCacheMu.RUnlock()
	}
	if !hit {
		b, err := fs.ReadFile(fsys, name+".br")
		if err != nil {
			return false
		}
		ct := mime.TypeByExtension(path.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		a = cachedAsset{body: b, etag: etagBytes(b), ct: ct}
		if fsys == defaultFiles {
			staticCacheMu.Lock()
			if len(brotliCache) >= brotliCacheMax {
				clear(brotliCache)
			}
			brotliCache[name] = a
			staticCacheMu.Unlock()
		}
	}
	h := w.Header()
	h.Set("Content-Type", a.ct)
	h.Set("Content-Encoding", "br")
	if !strings.Contains(h.Get("Vary"), "Accept-Encoding") {
		h.Add("Vary", "Accept-Encoding")
	}
	if NotModified(w, r, a.etag) {
		return true
	}
	h.Set("ETag", a.etag)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(a.body))
	return true
}

// withLoginSeed puts the sign-in seed into the page on /login only, as a data
// block. It never runs, so the script policy stays the same.
func withLoginSeed(b []byte, r *http.Request) []byte {
	out, _ := withLoginSeedFlag(b, r)
	return out
}

func withLoginSeedFlag(b []byte, r *http.Request) ([]byte, bool) {
	f := loginSeed.Load()
	if f == nil || !strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/login") || !bytes.Contains(b, []byte(LoginSeedMark)) {
		return b, false
	}
	j := (*f)(r)
	if len(j) == 0 {
		return b, false
	}
	tag := append(append([]byte(`<script type="application/json" id="holyarrs-signin-inline">`), j...), "</script>"...)
	return bytes.Replace(b, []byte(LoginSeedMark), tag, 1), true
}
