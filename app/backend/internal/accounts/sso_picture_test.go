package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
)

var (
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 255, 0, 255}
	blue  = color.RGBA{0, 0, 255, 255}
)

func TestSSOPictureAddress(t *testing.T) {
	for _, tc := range []struct {
		issuer, picture string
		ok              bool
	}{
		{"https://id.example.test", "https://id.example.test/me.png", true},
		{"https://id.example.test", "https://pictures.example.test/me.png", true},
		{"https://id.example.test", "http://id.example.test/me.png", false},
		{"https://id.example.test", "http://pictures.example.test/me.png", false},
		{"https://id.example.test", "https://user:pass@id.example.test/me.png", false},
		{"https://id.example.test", "data:image/png;base64,AAAA", false},
		{"https://id.example.test", "/me.png", false},
		{"https://id.example.test", "", false},
		{"https://id.example.test", "https://id.example.test/" + strings.Repeat("a", 2000), false},
		{"http://127.0.0.1:9000", "http://127.0.0.1:9000/me.png", true},
		{"http://127.0.0.1:9000", "http://127.0.0.1:9001/me.png", false},
	} {
		issuer, _ := url.Parse(tc.issuer)
		if got := ssoPicture(issuer, map[string]any{"picture": tc.picture}); (got != "") != tc.ok {
			t.Errorf("%.60s from %s: %.60q", tc.picture, tc.issuer, got)
		}
	}
	issuer, _ := url.Parse("https://id.example.test")
	if got := ssoPicture(issuer, map[string]any{"picture": 7}); got != "" {
		t.Errorf("a number: %q", got)
	}
}

// The picture is in the ID token, or in userinfo when that is asked for a name.
func TestOIDCPictureFromTokenOrUserInfo(t *testing.T) {
	f := newFakeOIDC(t)
	r, err := newOIDCRuntime(f.options())
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	f.picture = "https://pictures.example.test/token.png"
	if claims, err := b4Exchange(t, f, r, "c1"); err != nil || claims.picture != f.picture || f.infoAsked != 0 {
		t.Errorf("token: %q, userinfo asked %d times: %v", claims.picture, f.infoAsked, err)
	}
	f.picture, f.name, f.infoSub, f.infoName = "", pointer(""), "subject-1", "Ana"
	f.infoClaims = map[string]any{"picture": "https://pictures.example.test/info.png"}
	if claims, err := b4Exchange(t, f, r, "c2"); err != nil || claims.picture != "https://pictures.example.test/info.png" {
		t.Errorf("userinfo: %q: %v", claims.picture, err)
	}
}

// Only the provider's own host may be on the local network, also when it
// sends the picture's address on, and it gets no token with the question.
func TestSSOPictureStaysOffTheLocalNetwork(t *testing.T) {
	var asked atomic.Int32
	inside := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer inside.Close()
	var own *httptest.Server
	own = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the picture was asked for with a token")
		}
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, inside.URL, http.StatusFound)
		case "/moved":
			http.Redirect(w, r, own.URL+"/me.png", http.StatusFound)
		case "/me.png":
			_, _ = w.Write([]byte("picture"))
		case "/big":
			_, _ = w.Write(make([]byte, avatarMaxUpload+1))
		default:
			http.NotFound(w, r)
		}
	}))
	defer own.Close()
	r, err := newOIDCRuntime(OIDCOptions{Issuer: own.URL, ClientID: "holyarrs", RedirectURL: "http://127.0.0.1:18745/api/v1/auth/oidc/callback",
		AllowLocal: true, AllowLoopbackHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	for _, path := range []string{"/me.png", "/moved"} {
		if raw, err := r.readPicture(context.Background(), own.URL+path); err != nil || string(raw) != "picture" {
			t.Errorf("%s: %q %v", path, raw, err)
		}
	}
	for _, address := range []string{inside.URL, own.URL + "/away"} {
		if _, err := r.readPicture(context.Background(), address); !errors.Is(err, outbound.ErrAddressRefused) {
			t.Errorf("%s: %v", address, err)
		}
	}
	for _, path := range []string{"/big", "/gone"} {
		if _, err := r.readPicture(context.Background(), own.URL+path); err == nil {
			t.Errorf("%s was read", path)
		}
	}
	if asked.Load() != 0 {
		t.Error("another local host was reached")
	}
}

// The provider's picture comes and follows changes, one the person uploaded
// stays, and one they took out stays out. No picture stops a sign-in.
func TestSSOPictureFollowsTheProvider(t *testing.T) {
	provider := newFakeOIDC(t)
	show := func(h http.HandlerFunc) {
		provider.mu.Lock()
		provider.servePicture = h
		provider.mu.Unlock()
	}
	picture := func(c color.Color) {
		show(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pngOf(20, 20, c)) })
	}
	provider.picture = provider.srv.URL + "/me.png"
	opt := provider.options()
	opt.AllowJoin = true
	f := gated(t, Options{SSO: SSOOptions{OIDC: &opt}})
	owner := client(t)
	ownerCSRF := setupOwner(t, f, owner)

	come := func(c *http.Client, start, finish, csrf, subject string) person {
		t.Helper()
		authURL, _ := startOIDC(t, f, c, start, csrf)
		u, _ := url.Parse(authURL)
		provider.mu.Lock()
		provider.nonce, provider.subject = u.Query().Get("nonce"), subject
		provider.mu.Unlock()
		oidcCall(t, c, http.MethodGet, f.srv.URL+"/api/v1/auth/oidc/callback?state="+url.QueryEscape(u.Query().Get("state"))+"&code=accepted", "127.0.0.1:18745", "", nil)
		h := map[string]string{}
		if csrf != "" {
			h[CSRFHeader] = csrf
		}
		resp, body := call(t, c, http.MethodPost, f.srv.URL+finish, "", h)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", finish, resp.StatusCode, body)
		}
		var out struct {
			CSRF string `json:"csrf"`
		}
		_ = json.Unmarshal([]byte(body), &out)
		return person{c: c, csrf: out.CSRF}
	}
	signIn := func() person {
		t.Helper()
		return come(client(t), "/api/v1/auth/oidc/start", "/api/v1/auth/oidc/finish", "", "subject-ana")
	}
	is := func(when, subject string, want color.Color) {
		t.Helper()
		var jpg []byte
		_ = f.s.Read().QueryRow("SELECT jpeg FROM user_avatars a JOIN sso_links l ON l.user_id = a.user_id WHERE l.subject = ?", subject).Scan(&jpg)
		if want == nil {
			if jpg != nil {
				t.Errorf("%s: there is a picture", when)
			}
			return
		}
		img, err := jpeg.Decode(bytes.NewReader(jpg))
		if err != nil {
			t.Errorf("%s: no picture: %v", when, err)
			return
		}
		r, g, b, _ := img.At(128, 128).RGBA()
		wr, wg, wb, _ := want.RGBA()
		if r>>15 != wr>>15 || g>>15 != wg>>15 || b>>15 != wb>>15 {
			t.Errorf("%s: colour %d %d %d", when, r>>8, g>>8, b>>8)
		}
	}
	remove := func(p person) {
		t.Helper()
		if resp, _ := p.do(t, f, http.MethodDelete, "/api/v1/account/avatar", ""); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("remove: %d", resp.StatusCode)
		}
	}

	picture(red)
	signIn()
	is("first sign-in", "subject-ana", red)
	picture(green)
	signIn()
	is("changed at the provider", "subject-ana", green)
	show(http.NotFound)
	signIn()
	is("gone at the provider", "subject-ana", green)
	show(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<svg/>")) })
	ana := signIn()
	is("not a picture", "subject-ana", green)

	picture(red)
	if resp, _ := ana.put(t, f, "/api/v1/account/avatar", pngOf(20, 20, blue), ana.csrf); resp.StatusCode != http.StatusOK {
		t.Fatalf("upload: %d", resp.StatusCode)
	}
	ana = signIn()
	is("uploaded one", "subject-ana", blue)
	remove(ana)
	ana = signIn()
	is("uploaded one taken out", "subject-ana", red)
	remove(ana)
	signIn()
	is("the provider's taken out", "subject-ana", nil)

	come(owner, "/api/v1/auth/oidc/link", "/api/v1/auth/oidc/link-finish", ownerCSRF, "subject-owner")
	is("linked", "subject-owner", red)
}

// A picture isn't worth a long wait.
func TestSSOPictureDoesNotHoldUpSignIn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	r, err := newOIDCRuntime(OIDCOptions{Issuer: srv.URL, ClientID: "holyarrs", RedirectURL: "http://127.0.0.1:18745/api/v1/auth/oidc/callback", AllowLoopbackHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	f := gated(t, Options{})
	ownerOf(t, f)
	start := time.Now()
	f.a.keepSSOPicture(context.Background(), r, 1, srv.URL+"/me.png")
	if took := time.Since(start); took > ssoPictureWait+2*time.Second {
		t.Errorf("waited %s", took)
	}
}
