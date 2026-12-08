package accounts

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// #1350: the browser kept an old session cookie of the same name (for the
// parent domain, or a longer path) and sends it ahead of the new one. The
// live one must still sign the request in, for reads, writes and sign-out.
func TestDuplicateSessionCookieDeadFirst(t *testing.T) {
	f := setup(t, Options{})
	c := client(t)
	csrf := setupOwner(t, f, c)
	u, _ := url.Parse(f.srv.URL)
	var live *http.Cookie
	for _, ck := range c.Jar.Cookies(u) {
		if strings.HasPrefix(ck.Name, CookieName) {
			live = ck
		}
	}
	if live == nil {
		t.Fatal("no session cookie after setup")
	}
	bare := &http.Client{}
	send := func(method, path, cookie string, hdr map[string]string) int {
		t.Helper()
		h := map[string]string{"Cookie": cookie, "Origin": f.srv.URL}
		for k, v := range hdr {
			h[k] = v
		}
		resp, _ := call(t, bare, method, f.srv.URL+path, "", h)
		return resp.StatusCode
	}
	dead := live.Name + "=deadbeef"
	both := dead + "; " + live.Name + "=" + live.Value

	if got := send("GET", "/api/v1/auth/me", dead, nil); got != 401 {
		t.Fatalf("dead cookie alone: %d, want 401", got)
	}
	if got := send("GET", "/api/v1/auth/me", both, nil); got != 200 {
		t.Fatalf("dead cookie sent first: %d, want 200", got)
	}
	if got := send("GET", "/api/v1/auth/me", CookieName+"=deadbeef; "+live.Name+"="+live.Value, nil); got != 200 {
		t.Fatalf("dead plain-named cookie first: %d, want 200", got)
	}
	if got := send("POST", "/api/v1/titles", both, map[string]string{CSRFHeader: csrf}); got != 200 {
		t.Fatalf("write with dead cookie first: %d, want 200", got)
	}
	// Many dead cookies first: only a few are looked up.
	many := strings.Repeat(dead+"; ", maxSessionCookies) + live.Name + "=" + live.Value
	if got := send("GET", "/api/v1/auth/me", many, nil); got != 401 {
		t.Fatalf("more than %d candidates: %d, want 401", maxSessionCookies, got)
	}
	// Sign-out ends the live session, not the dead one.
	if got := send("POST", "/api/v1/auth/logout", both, map[string]string{CSRFHeader: csrf}); got != 204 {
		t.Fatalf("logout: %d, want 204", got)
	}
	if got := send("GET", "/api/v1/auth/me", live.Name+"="+live.Value, nil); got != 401 {
		t.Fatalf("after logout: %d, want 401", got)
	}
}
