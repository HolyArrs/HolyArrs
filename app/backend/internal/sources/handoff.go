package sources

import (
	"crypto/rand"
	"encoding/base32"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// A browser add-on hands a signed-in site's cookie to one Source. It holds no
// HolyArrs sign-in: the person makes a short code for that Source on its edit
// screen, the add-on sends the code with the cookie, and the code works once,
// for ten minutes, for that Source only.

const (
	handoffLife    = 10 * time.Minute
	handoffMaxLen  = 4096
	handoffMisses  = 20 // wrong codes in one window before every code is refused
	handoffMissFor = time.Minute
)

type handoffCode struct {
	source int64
	until  time.Time
}

// handoffCodes keeps the live codes in memory; a restart drops them.
type handoffCodes struct {
	mu      sync.Mutex
	codes   map[string]handoffCode
	misses  int
	missEnd time.Time
}

func (c *handoffCodes) make(source int64, now time.Time) (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.codes == nil {
		c.codes = map[string]handoffCode{}
	}
	for k, v := range c.codes {
		if v.source == source || now.After(v.until) {
			delete(c.codes, k)
		}
	}
	c.codes[code] = handoffCode{source: source, until: now.Add(handoffLife)}
	return code, nil
}

// take returns the Source a code was made for and uses the code up. A code
// that does not fit counts as a miss; too many misses close the door for a minute.
func (c *handoffCodes) take(code string, now time.Time) (int64, bool) {
	code = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.After(c.missEnd) {
		c.misses, c.missEnd = 0, now.Add(handoffMissFor)
	}
	if c.misses >= handoffMisses {
		return 0, false
	}
	v, ok := c.codes[code]
	if !ok || now.After(v.until) {
		c.misses++
		delete(c.codes, code)
		return 0, false
	}
	delete(c.codes, code)
	return v.source, true
}

func (h *Handlers) handoffRoutes(m *webserver.Router) {
	m.Handle("POST /api/v1/sources/{id}/handoff", webserver.PermSettings, http.HandlerFunc(h.makeHandoff)) // makes the one-time code a browser add-on sends with a site cookie
	m.Handle("POST /api/v1/sources/handoff", webserver.NeedPublic, http.HandlerFunc(h.receiveHandoff))     // a browser add-on sends a site cookie with a one-time code, so the code is the key
}

// takesCookie says a Source signs in to its site with a browser cookie.
func takesCookie(site string) bool {
	if site == "iptorrents" {
		return true
	}
	card := cards.Current()[site]
	return card != nil && card.SignIn.Type == "cookie"
}

func (h *Handlers) makeHandoff(w http.ResponseWriter, r *http.Request) {
	if !webserver.RequireStrong(w, r) {
		return
	}
	id, ok := sourceID(w, r)
	if !ok {
		return
	}
	var src domain.Source
	if err := database.Get(r.Context(), h.Store.Read(), "sources", id, &src); err != nil {
		sourceError(w, err)
		return
	}
	if src.Format != "site" || !takesCookie(src.Extra[extraSiteKind]) {
		webserver.Fail(w, http.StatusBadRequest, "this Source does not sign in with a browser cookie")
		return
	}
	code, err := h.handoff.make(id, time.Now())
	if err != nil {
		webserver.Internal(w, "sources", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"code": code, "expires_in": int(handoffLife.Seconds())})
}

type handoffBody struct {
	Code   string `json:"code"`
	Cookie string `json:"cookie"`
	Agent  string `json:"agent"`
}

func (h *Handlers) receiveHandoff(w http.ResponseWriter, r *http.Request) {
	var in handoffBody
	if !webserver.Decode(w, r, &in, "send code (from the Source's edit screen), cookie (the browser cookie) and optional agent (the browser user agent)") {
		return
	}
	cookie := iptCookie(in.Cookie)
	if cookie == "" || len(cookie) > handoffMaxLen {
		webserver.Fail(w, http.StatusBadRequest, "send the site's cookie as one line")
		return
	}
	if len(strings.TrimSpace(in.Agent)) > 500 || strings.ContainsAny(in.Agent, "\r\n") {
		webserver.Fail(w, http.StatusBadRequest, ErrSiteLogin.Error())
		return
	}
	id, ok := h.handoff.take(in.Code, time.Now())
	if !ok {
		webserver.Fail(w, http.StatusForbidden, "that code is wrong or has run out; make a new one on the Source's edit screen")
		return
	}
	login := "cookie"
	agent := in.Agent
	var src domain.Source
	if err := database.Get(r.Context(), h.Store.Read(), "sources", id, &src); err != nil {
		sourceError(w, err)
		return
	}
	x, err := Change(r.Context(), h.Store, h.Vault, id, Input{Name: src.Name, APIKey: cookie, SiteLogin: &login, SiteAgent: &agent}, actorOf(r))
	if err != nil {
		sourceError(w, err)
		return
	}
	h.PublishSource(x)
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"name": x.Name})
}
