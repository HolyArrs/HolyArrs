package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// A secret saved for another way of signing in is never sent as a key: a
// browser cookie (also after a backup restore or an import brought the old
// pair back), or a whole cookie line where a user id goes beside the key.
func TestSecretIsNeverSentTheWrongWay(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.URL.String()+" "+r.Header.Get("Cookie"))
	}))
	t.Cleanup(srv.Close)
	ref := int64(1)
	for _, c := range []struct {
		login, user, secret string
	}{
		{"cookie", "5", "uid=1; pass=topsecret"},
		{"cookie", "5", "topsecretbare"},
		{"", "5", "uid=1; pass=topsecret"},
		{"", "", "u=5;tp=topsecret"},
		{"", "", "topsecretbare"},
	} {
		src := domain.Source{URL: srv.URL, Format: "site", Protocol: "torrent", AllowLocal: true, SecretRef: &ref,
			Extra: map[string]string{extraSiteKind: "iptorrents", extraSiteLogin: c.login, extraSiteUser: c.user}}
		cfg, err := ConfigFor(context.Background(), src, oneSecret(c.secret))
		if err != nil {
			t.Fatal(err)
		}
		client := New(cfg)
		var se *Error
		_, err = client.Search(context.Background(), Query{Title: "x"})
		if !errors.As(err, &se) || se.Kind != KindLoginRefused || strings.Contains(err.Error(), "topsecret") {
			t.Errorf("%+v: search %v", c, err)
		}
		if _, err = client.Feed(context.Background(), nil); err == nil {
			t.Errorf("%+v: feed worked", c)
		}
		if h, err := FileHeader(context.Background(), src, oneSecret(c.secret)); h != nil || err != nil {
			t.Errorf("%+v: header %v %v", c, h, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 0 {
		t.Fatalf("requests sent: %q", seen)
	}
}

// Until the site list arrives a saved Source says so and nothing is held
// against it; when it arrives the Source is as before.
func TestSourceWaitsForTheSiteList(t *testing.T) {
	src := domain.Source{Format: "site", State: "enabled", Extra: map[string]string{extraSiteKind: "not-there-yet"}}
	h := HealthOf(src)
	if h.State != StateUnreachable || h.Block != BlockSiteGone {
		t.Fatalf("%+v", h)
	}
	_, err := New(Config{Format: "site", Site: "not-there-yet", Protocol: "torrent"}).Search(context.Background(), Query{Title: "x"})
	if !noRequest(err) {
		t.Fatalf("%v", err)
	}
	card := *testCard(t, "knaben")
	card.ID = "not-there-yet"
	defer cards.UseForTest(map[string]*cards.Card{card.ID: &card})()
	if h := HealthOf(src); h.State != StateWorking {
		t.Fatalf("after the list: %+v", h)
	}
}
