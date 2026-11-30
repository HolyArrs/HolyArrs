package accounts

import (
	"context"
	"database/sql"
	"strings"
	"sync/atomic"
	"testing"
)

const mediaIDHeader = "Remote-Jellyfin-Id"

func forwardMediaOptions(header string) Options {
	o := forwardOptions(true)
	o.SSO.Forward.MediaIDHeader = header
	return o
}

func forwardAs(t *testing.T, f *fixture, subject, mediaID string) (int, string) {
	t.Helper()
	h := map[string]string{"Remote-User": subject}
	if mediaID != "" {
		h[mediaIDHeader] = mediaID
	}
	resp, body := call(t, client(t), "POST", f.srv.URL+"/api/v1/auth/forward/login", "", h)
	return resp.StatusCode, body
}

func countAny(t *testing.T, f *fixture, q string, args ...any) (n int) {
	t.Helper()
	if err := f.a.s.Read().QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// jellyfinLinkUser is the user a Jellyfin id is linked to, 0 when none.
func jellyfinLinkUser(t *testing.T, f *fixture, id string) (u int64) {
	t.Helper()
	err := f.a.s.Read().QueryRowContext(context.Background(), "SELECT user_id FROM user_links WHERE provider = 'jellyfin' AND external_id = ?", id).Scan(&u)
	if err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	return u
}

func forwardLinkUser(t *testing.T, f *fixture, subject string) (u int64) {
	t.Helper()
	err := f.a.s.Read().QueryRowContext(context.Background(), "SELECT user_id FROM sso_links WHERE kind = 'forward_auth' AND subject = ?", subject).Scan(&u)
	if err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	return u
}

func TestForwardAuthMediaID(t *testing.T) {
	users := func(f *fixture) int { return countAny(t, f, "SELECT count(*) FROM users") }

	t.Run("c: new person gets the Jellyfin link too", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		ownerOf(t, f)
		if code, body := forwardAs(t, f, "Mum", "abc123"); code != 200 {
			t.Fatalf("join: %d %s", code, body)
		}
		u := forwardLinkUser(t, f, "Mum")
		if u == 0 || jellyfinLinkUser(t, f, "abc123") != u {
			t.Fatalf("jellyfin link missing: sso user %d, link user %d", u, jellyfinLinkUser(t, f, "abc123"))
		}
	})

	t.Run("a: existing proxy person gets the id added", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		ownerOf(t, f)
		forwardAs(t, f, "Mum", "") // joined before the id was sent
		u := forwardLinkUser(t, f, "Mum")
		if jellyfinLinkUser(t, f, "abc123") != 0 {
			t.Fatal("link existed before backfill")
		}
		if code, _ := forwardAs(t, f, "Mum", "abc123"); code != 200 {
			t.Fatal("sign-in refused")
		}
		if jellyfinLinkUser(t, f, "abc123") != u || users(f) != 2 {
			t.Fatalf("backfill failed: link user %d want %d, users %d", jellyfinLinkUser(t, f, "abc123"), u, users(f))
		}
	})

	t.Run("b: Jellyfin page person later comes through the proxy", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		own := ownerOf(t, f)
		var logouts atomic.Int32
		ms := fakeMediaServer(t, &logouts)
		own.do(t, f, "PUT", "/api/v1/auth/settings", `{"jellyfin":{"on":true,"url":"`+ms.URL+`","join":"everyone"},"confirm_everyone":true}`)
		resp, out := call(t, client(t), "POST", f.srv.URL+"/api/v1/auth/media-server/jellyfin", `{"name":"mum","password":"right"}`, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("jellyfin sign-in: %d %s", resp.StatusCode, out)
		}
		u := jellyfinLinkUser(t, f, "abc123")
		before := users(f)
		if code, body := forwardAs(t, f, "Mum", "abc123"); code != 200 {
			t.Fatalf("proxy sign-in: %d %s", code, body)
		}
		if users(f) != before || forwardLinkUser(t, f, "Mum") != u {
			t.Fatalf("second account made: users %d->%d, proxy user %d want %d", before, users(f), forwardLinkUser(t, f, "Mum"), u)
		}
	})

	t.Run("reverse: proxy person later uses the Jellyfin page", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		own := ownerOf(t, f)
		var logouts atomic.Int32
		ms := fakeMediaServer(t, &logouts)
		own.do(t, f, "PUT", "/api/v1/auth/settings", `{"jellyfin":{"on":true,"url":"`+ms.URL+`","join":"everyone"},"confirm_everyone":true}`)
		forwardAs(t, f, "Mum", "abc123")
		u, before := forwardLinkUser(t, f, "Mum"), users(f)
		resp, out := call(t, client(t), "POST", f.srv.URL+"/api/v1/auth/media-server/jellyfin", `{"name":"mum","password":"right"}`, nil)
		if resp.StatusCode != 200 || users(f) != before || jellyfinLinkUser(t, f, "abc123") != u {
			t.Fatalf("jellyfin page made another account: %d %s users %d->%d", resp.StatusCode, out, before, users(f))
		}
	})

	t.Run("rename: same id under a new proxy name keeps the person", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		ownerOf(t, f)
		forwardAs(t, f, "Mum", "abc123")
		u := forwardLinkUser(t, f, "Mum")
		if code, b := forwardAs(t, f, "mum", "abc123"); code != 200 {
			t.Log(b)
			t.Fatal("renamed sign-in refused")
		}
		if forwardLinkUser(t, f, "mum") != u || users(f) != 2 {
			t.Fatalf("rename split the person: proxy user %d want %d, users %d", forwardLinkUser(t, f, "mum"), u, users(f))
		}
	})

	t.Run("id already linked to someone else: both left alone", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		ownerOf(t, f)
		forwardAs(t, f, "Mum", "abc123")
		forwardAs(t, f, "Dad", "")
		mum, dad := forwardLinkUser(t, f, "Mum"), forwardLinkUser(t, f, "Dad")
		if code, _ := forwardAs(t, f, "Dad", "abc123"); code != 200 {
			t.Fatal("sign-in refused")
		}
		if jellyfinLinkUser(t, f, "abc123") != mum || forwardLinkUser(t, f, "Dad") != dad || users(f) != 3 {
			t.Fatal("conflicting id moved or merged people")
		}
		if countAny(t, f, "SELECT count(*) FROM user_links WHERE user_id = ?", dad) != 0 {
			t.Fatal("Dad got a link he must not have")
		}
	})

	t.Run("header absent: unchanged behaviour", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		ownerOf(t, f)
		forwardAs(t, f, "Mum", "")
		if countAny(t, f, "SELECT count(*) FROM user_links") != 0 {
			t.Fatal("link made without an id")
		}
	})

	t.Run("option off: the header is ignored", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(""))
		ownerOf(t, f)
		forwardAs(t, f, "Mum", "abc123")
		if countAny(t, f, "SELECT count(*) FROM user_links") != 0 {
			t.Fatal("header honoured while the option is off")
		}
	})

	t.Run("untrusted peer or bad header: no id used", func(t *testing.T) {
		f := gated(t, forwardMediaOptions(mediaIDHeader))
		ownerOf(t, f)
		forwardAs(t, f, "Mum", "")
		u := forwardLinkUser(t, f, "Mum")
		for _, bad := range []string{"a,b", strings.Repeat("x", 101)} {
			forwardAs(t, f, "Mum", bad)
		}
		if countAny(t, f, "SELECT count(*) FROM user_links") != 0 || forwardLinkUser(t, f, "Mum") != u {
			t.Fatal("malformed id was used")
		}
		f.a.ssoNow().forward.peers = nil
		if code, _ := forwardAs(t, f, "Mum", "abc123"); code != 403 || countAny(t, f, "SELECT count(*) FROM user_links") != 0 {
			t.Fatal("untrusted peer's id was used")
		}
	})
}

func TestForwardAuthMediaIDHeaderName(t *testing.T) {
	for _, h := range []string{"Bad Header", "x:y", "a\nb"} {
		if _, err := newForwardRuntime(ForwardAuthOptions{Issuer: "https://proxy.example.test", TrustedPeers: []string{"127.0.0.1"}, MediaIDHeader: h}); err == nil {
			t.Fatalf("header name %q accepted", h)
		}
	}
}
