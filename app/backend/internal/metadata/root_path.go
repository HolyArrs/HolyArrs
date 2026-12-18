package metadata

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The metadata server answers the same paths under /metadata/ as under
// /v1/ (same route, same answer), so api.holyarrs.com reads by root:
// /metadata/... is the metadata server, /addons/... the add-on store.
// RootPath sends the default server's /v1/ calls as /metadata/ and falls
// back to /v1/ when the server does not know the new root yet (404) or
// the call fails on the network. 401, 403, 429 and every other answer are
// passed on as they came. Code above keeps writing /v1/ addresses.
type RootPath struct {
	Next http.RoundTripper
	// Host is the server the switch applies to (default: DefaultServiceURL).
	Host string
	// Now is the clock (tests).
	Now func() time.Time

	mu      sync.Mutex
	known   bool      // /metadata/ answered with something other than 404
	v1Until time.Time // /metadata/ is missing on the server: use /v1/ until then
}

// rootPathRecheck is how long /v1/ is used after the server showed it has
// no /metadata/ root, before trying again.
const rootPathRecheck = time.Hour

func (p *RootPath) RoundTrip(req *http.Request) (*http.Response, error) {
	next := p.Next
	if next == nil {
		next = http.DefaultTransport
	}
	host := p.Host
	if host == "" {
		if u, err := url.Parse(DefaultServiceURL); err == nil {
			host = u.Host
		}
	}
	if req.URL.Host != host || !strings.HasPrefix(req.URL.Path, "/v1/") || (req.Body != nil && req.Body != http.NoBody) {
		return next.RoundTrip(req)
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	p.mu.Lock()
	known, useV1 := p.known, now().Before(p.v1Until)
	p.mu.Unlock()
	if useV1 {
		return next.RoundTrip(req)
	}
	alt := req.Clone(req.Context())
	alt.URL.Path = "/metadata/" + strings.TrimPrefix(req.URL.Path, "/v1/")
	alt.URL.RawPath = ""
	resp, err := next.RoundTrip(alt)
	if err == nil && (resp.StatusCode != http.StatusNotFound || known) {
		if !known {
			p.mu.Lock()
			p.known = true
			p.mu.Unlock()
		}
		return resp, nil
	}
	if req.Context().Err() != nil {
		return resp, err
	}
	if resp != nil {
		resp.Body.Close()
	}
	old, oerr := next.RoundTrip(req)
	if err == nil && oerr == nil && old.StatusCode != http.StatusNotFound {
		// The old root knows this path and the new one does not.
		p.mu.Lock()
		p.v1Until = now().Add(rootPathRecheck)
		p.mu.Unlock()
	}
	return old, oerr
}
