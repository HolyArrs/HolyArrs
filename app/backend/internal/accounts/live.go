package accounts

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

type liveAuthMemoKey struct{}

// liveAuthMemo avoids re-querying SQLite on every 15s SSE heartbeat when the
// main DB has not changed (MainTag). Still enforces local_network checks.
type liveAuthMemo struct {
	mu      sync.Mutex
	tag     string
	viewer  webserver.LiveViewer
	ok      bool
	checked bool
	until   time.Time
}

// LiveViewer is who holds a /live stream: managers receive every event,
// anyone else only events for their own items. Without sign-in (a nil)
// everyone runs the app.
func (a *Auth) LiveViewer(r *http.Request) webserver.LiveViewer {
	who, ok := webserver.From(r.Context())
	if !ok {
		return webserver.LiveViewer{All: a == nil, Approve: a == nil}
	}
	return webserver.LiveViewer{UserID: who.UserID, All: who.Has(webserver.PermManageLibrary), Approve: who.Has(webserver.PermApprove)}
}

// LiveViewerNow is LiveViewer read again from the sign-in itself, for a
// stream that is already open: false once that sign-in no longer works.
func (a *Auth) LiveViewerNow(r *http.Request) (webserver.LiveViewer, bool) {
	if a == nil {
		return a.LiveViewer(r), true
	}
	memo, _ := r.Context().Value(liveAuthMemoKey{}).(*liveAuthMemo)
	tag := a.s.MainTag()
	now := a.now()
	if memo != nil {
		memo.mu.Lock()
		// Skip DB re-queries when no main DB write occurred since the last check
		// and no session/idle/invite expiry boundary has been reached.
		if memo.checked && memo.tag == tag && tag != "" && (memo.until.IsZero() || now.Before(memo.until)) {
			v, ok := memo.viewer, memo.ok
			memo.mu.Unlock()
			return v, ok
		}
		memo.mu.Unlock()
	}
	// An administrator who must turn on two-factor first is refused every
	// route but My account, so an open stream ends too.
	who, until, ok := a.stillUntil(r)
	var v webserver.LiveViewer
	if !ok || who.MustTwoFactor {
		ok = false
	} else {
		v = webserver.LiveViewer{UserID: who.UserID, All: who.Has(webserver.PermManageLibrary), Approve: who.Has(webserver.PermApprove)}
	}
	if memo != nil {
		memo.mu.Lock()
		memo.tag, memo.viewer, memo.ok, memo.checked, memo.until = tag, v, ok, true, until
		memo.mu.Unlock()
	}
	return v, ok
}

// LiveRecheck has every open /live stream check its viewer again after a
// write to the sign-in or people routes: a sign-out, ended sessions, a
// disabled account or changed rights end the streams they no longer fit.
func LiveRecheck(live *webserver.LiveHub, h http.Handler) http.Handler {
	if live == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if r.Method != http.MethodGet && r.Method != http.MethodHead &&
			(strings.HasPrefix(r.URL.Path, "/api/v1/auth/") || strings.HasPrefix(r.URL.Path, "/api/v1/users")) {
			live.Recheck()
		}
	})
}

// LiveRoutes serves GET /live (when live is on) and POST
// /api/v1/live/interest; a counted interest call runs wake.
func (a *Auth) LiveRoutes(m *http.ServeMux, live *webserver.LiveHub, interest *webserver.Interest, wake func()) {
	if live != nil {
		h := live.Checked(a.LiveViewerNow)
		m.Handle("GET /live", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if a != nil {
				r = a.WithSessionFamily(r)
				r = r.WithContext(context.WithValue(r.Context(), liveAuthMemoKey{}, &liveAuthMemo{}))
			}
			h.ServeHTTP(w, r)
		}))
	}
	m.HandleFunc("POST /api/v1/live/interest", func(w http.ResponseWriter, r *http.Request) { interest.Serve(w, r, wake) })
}
