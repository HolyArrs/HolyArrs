package alerts

import (
	"net/http"
	"sync"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

var (
	publicClientOnce sync.Once
	publicClient     *http.Client
	localClientOnce  sync.Once
	localClient      *http.Client
)

// dialer gives outbound HTTP dials for one Alert. Without AllowLocal it
// refuses this machine and the local network, checking every address after
// DNS; cloud metadata addresses are refused even then.
func dialer(a domain.Alert) *outbound.Dialer {
	if a.AllowLocal {
		return outbound.PolicyDialer(outbound.NotMetadata)
	}
	return outbound.PolicyDialer(outbound.PublicOnly)
}

func newAlertClient(allowLocal bool) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil // the policy must see the real address
	t.DialContext = dialer(domain.Alert{AllowLocal: allowLocal}).DialContext
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     t,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// client returns a shared HTTP client for one Alert's network policy.
// Redirects are never followed, so the message (and the link's token) cannot
// be sent on.
func client(a domain.Alert) *http.Client {
	if a.AllowLocal {
		localClientOnce.Do(func() { localClient = newAlertClient(true) })
		return localClient
	}
	publicClientOnce.Do(func() { publicClient = newAlertClient(false) })
	return publicClient
}
