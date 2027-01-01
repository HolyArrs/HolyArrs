package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

// The theme song providers. Only these hosts are ever asked, and on each
// only the paths a lookup needs, so a link read from a page cannot send
// HolyArrs anywhere else.
const (
	ThemerrDBURL       = "https://themerr.lizardbyte.dev"
	TelevisionTunesURL = "https://televisiontunes.com"
)

const (
	themePageLimit  = 2 << 20   // a search, title or track page
	themeJSONLimit  = 512 << 10 // one ThemerrDB record
	themeAudioLimit = 20 << 20  // one theme song
	themeCacheTTL   = 6 * time.Hour
	themeCacheMax   = 256
	themeRedirects  = 3
)

var (
	// errThemeHost says a link points outside the provider hosts and paths.
	errThemeHost = errors.New("this link is not on a theme song provider")
	// errThemeTooBig says an answer is larger than a theme song can be.
	errThemeTooBig = errors.New("the answer is too large")
	// errThemeNotFound says the provider has no such page or record.
	errThemeNotFound = errors.New("not found")
	// errThemeStopped says the work was turned off before a request.
	errThemeStopped = errors.New("theme songs were turned off")
)

type themeStillKey struct{}

// withStill carries a check that theme work may still go on. Every request
// asks it after waiting its turn, so turning the setting off stops the
// next request, not only the next title.
func withStill(ctx context.Context, still func() bool) context.Context {
	return context.WithValue(ctx, themeStillKey{}, still)
}

func stillOn(ctx context.Context) bool {
	still, ok := ctx.Value(themeStillKey{}).(func() bool)
	return !ok || still()
}

// themeFetch asks the theme song providers: allowlisted hosts and paths,
// bounded answers, one request at a time per host with a gap between them,
// a short cache of pages, and the outbound breaker.
type themeFetch struct {
	HTTP *http.Client
	// Themerr and Tunes are the provider addresses; tests point them at
	// stand-ins.
	Themerr, Tunes string
	// Gap is the least time between two requests to one host.
	Gap time.Duration
	Now func() time.Time

	mu    sync.Mutex
	cache map[string]themeCached
	pace  map[string]*themePace
}

type themeCached struct {
	body  []byte
	err   error
	until time.Time
}

type themePace struct {
	mu   sync.Mutex
	next time.Time
}

func newThemeFetch(client *http.Client, themerr, tunes string) *themeFetch {
	f := &themeFetch{HTTP: client, Themerr: strings.TrimRight(themerr, "/"), Tunes: strings.TrimRight(tunes, "/"), Gap: time.Second}
	if f.HTTP == nil {
		f.HTTP = ArtworkClient()
	}
	// A redirect is followed only to an allowed host and path, and only a
	// few times; the client is a copy so the caller's own stays as it was.
	c := *f.HTTP
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= themeRedirects {
			return errors.New("too many redirects")
		}
		if !f.allowed(req.URL) {
			return errThemeHost
		}
		// A redirect is a request of its own: it waits its turn and is
		// not made once theme songs were turned off meanwhile.
		if err := f.wait(req.Context(), req.URL.Host); err != nil {
			return err
		}
		if !stillOn(req.Context()) {
			return errThemeStopped
		}
		return nil
	}
	f.HTTP = &c
	return f
}

func (f *themeFetch) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// allowed says u is on a provider host and a path a lookup uses.
func (f *themeFetch) allowed(u *neturl.URL) bool {
	if u == nil || u.User != nil || u.Fragment != "" {
		return false
	}
	for _, base := range []string{f.Themerr, f.Tunes} {
		b, err := neturl.Parse(base)
		if err != nil || b.Host == "" {
			continue
		}
		if !strings.EqualFold(u.Scheme, b.Scheme) || !strings.EqualFold(u.Host, b.Host) {
			continue
		}
		p := u.EscapedPath()
		if strings.Contains(p, "..") || strings.Contains(p, "//") {
			return false
		}
		if base == f.Themerr {
			return themerrPath(u.Path)
		}
		return tunesPath(u.Path)
	}
	return false
}

// themerrPath is a ThemerrDB record: /ThemerrDB/<type>/<source>/<id>.json.
func themerrPath(p string) bool {
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	if len(parts) != 4 || parts[0] != "ThemerrDB" || !strings.HasSuffix(parts[3], ".json") {
		return false
	}
	switch parts[1] + "/" + parts[2] {
	case "movies/themoviedb", "movies/imdb", "tv_shows/themoviedb":
		return true
	}
	return false
}

// tunesPath is a TelevisionTunes search, title, track, download or audio
// file address.
func tunesPath(p string) bool {
	switch {
	case p == "/search", p == "/download.php":
		return true
	case strings.HasPrefix(p, "/show/"):
		return !strings.Contains(strings.TrimPrefix(p, "/show/"), "/")
	case strings.HasPrefix(p, "/uploads/audio/"):
		rest := strings.TrimPrefix(p, "/uploads/audio/")
		return rest != "" && !strings.Contains(rest, "/") && strings.EqualFold(path.Ext(rest), ".mp3")
	}
	// A track page sits at the top: /<track>.html.
	rest := strings.TrimPrefix(p, "/")
	return rest != "" && !strings.Contains(rest, "/") && strings.HasSuffix(rest, ".html")
}

// resolve turns a link read from a provider page into an absolute address
// on that provider, or fails when it leads anywhere else.
func (f *themeFetch) resolve(base, ref string) (string, error) {
	b, err := neturl.Parse(base)
	if err != nil {
		return "", err
	}
	r, err := neturl.Parse(strings.TrimSpace(ref))
	if err != nil {
		return "", errThemeHost
	}
	u := b.ResolveReference(r)
	if !f.allowed(u) {
		return "", errThemeHost
	}
	return u.String(), nil
}

// page answers a provider page or record, from the cache while it is fresh.
// A missing page is errThemeNotFound and is cached as well.
func (f *themeFetch) page(ctx context.Context, raw string, limit int64) ([]byte, error) {
	f.mu.Lock()
	if c, ok := f.cache[raw]; ok && f.now().Before(c.until) {
		f.mu.Unlock()
		return c.body, c.err
	}
	f.mu.Unlock()
	body, err := f.get(ctx, raw, limit, "text/html, application/json")
	if err == nil || errors.Is(err, errThemeNotFound) {
		f.remember(raw, body, err)
	}
	return body, err
}

func (f *themeFetch) remember(raw string, body []byte, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cache == nil {
		f.cache = map[string]themeCached{}
	}
	now := f.now()
	if len(f.cache) >= themeCacheMax {
		for k, c := range f.cache {
			if !now.Before(c.until) {
				delete(f.cache, k)
			}
		}
		// Still full of fresh pages: drop any one, the cache is only a help.
		for k := range f.cache {
			if len(f.cache) < themeCacheMax {
				break
			}
			delete(f.cache, k)
		}
	}
	f.cache[raw] = themeCached{body: body, err: err, until: now.Add(themeCacheTTL)}
}

// audio answers a theme song file, never cached.
func (f *themeFetch) audio(ctx context.Context, raw string) ([]byte, error) {
	return f.get(ctx, raw, themeAudioLimit, "audio/mpeg")
}

// get asks one allowed address and reads at most limit bytes.
func (f *themeFetch) get(ctx context.Context, raw string, limit int64, accept string) ([]byte, error) {
	u, err := neturl.Parse(raw)
	if err != nil || !f.allowed(u) {
		return nil, errThemeHost
	}
	if err := f.wait(ctx, u.Host); err != nil {
		return nil, err
	}
	if !stillOn(ctx) {
		return nil, errThemeStopped
	}
	op, err := outbound.Begin(ctx, outbound.Target{Kind: "theme_songs", Identity: []string{strings.ToLower(u.Host)}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		op.Finish(outbound.TerminalFailure)
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if ua := strings.TrimSpace(themeUserAgent); ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	resp, err := f.HTTP.Do(req)
	if err != nil {
		op.Finish(outbound.HTTPOutcome(0, err, ctx))
		return nil, err
	}
	defer resp.Body.Close()
	// A missing record is an answer, not a failing provider.
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		op.Finish(outbound.Success)
		return nil, errThemeNotFound
	}
	if resp.StatusCode != http.StatusOK {
		op.Finish(outbound.HTTPOutcome(resp.StatusCode, nil, ctx))
		return nil, fmt.Errorf("%s answered %s", u.Host, resp.Status)
	}
	if resp.ContentLength > limit {
		op.Finish(outbound.Success)
		return nil, errThemeTooBig
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		op.Finish(outbound.HTTPOutcome(0, err, ctx))
		return nil, err
	}
	op.Finish(outbound.Success)
	if int64(len(body)) > limit {
		return nil, errThemeTooBig
	}
	return body, nil
}

// wait keeps the gap between two requests to one host.
func (f *themeFetch) wait(ctx context.Context, host string) error {
	f.mu.Lock()
	if f.pace == nil {
		f.pace = map[string]*themePace{}
	}
	p := f.pace[strings.ToLower(host)]
	if p == nil {
		p = &themePace{}
		f.pace[strings.ToLower(host)] = p
	}
	f.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if d := p.next.Sub(f.now()); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	p.next = f.now().Add(f.Gap)
	return nil
}

// themeUserAgent names HolyArrs to the providers; the wiring sets the version.
var themeUserAgent = "HolyArrs"

// SetThemeUserAgent sets the name HolyArrs gives the theme song providers.
func SetThemeUserAgent(ua string) { themeUserAgent = ua }
