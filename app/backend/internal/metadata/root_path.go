package metadata

import (
	"net/http"
	"net/url"
	"strings"
)

// api.holyarrs.com reads by root: /metadata/v1/... is the metadata server,
// /addons/... the add-on store. RootPath sends every call to the default
// server (reads, the install count, pictures) under /metadata/v1/ instead
// of /v1/. There is no fallback: /metadata/v1/ is the only path the server
// answers from 1.4.7, and a breaking change gets a new /metadata/v2/. Code
// above keeps writing /v1/ addresses, so the switch lives in this one place.
type RootPath struct {
	Next http.RoundTripper
	// Host is the server the switch applies to (default: DefaultServiceURL).
	Host string
}

func (p *RootPath) RoundTrip(req *http.Request) (*http.Response, error) {
	next := p.Next
	if next == nil {
		next = http.DefaultTransport
	}
	host := p.Host
	if host == "" {
		host = DefaultServiceURL
	} else if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	want := ""
	if u, err := url.Parse(host); err == nil {
		want = u.Hostname()
	}
	// Hostname, not Host, so an explicit :443 still counts.
	if !strings.EqualFold(req.URL.Hostname(), want) {
		return next.RoundTrip(req)
	}
	path := ""
	if rest, ok := strings.CutPrefix(req.URL.Path, "/v1/"); ok {
		path = "/metadata/v1/" + rest
	} else if req.URL.Path == "/readyz" {
		// Health.ask asks the origin, as the server's readiness probe used
		// to live at the root; from 1.4.7 the server answers it under
		// /metadata/v1/ like every other call.
		path = "/metadata/v1/readyz"
	} else {
		return next.RoundTrip(req)
	}
	alt := req.Clone(req.Context())
	alt.URL.Path = path
	alt.URL.RawPath = ""
	return next.RoundTrip(alt)
}
