package sources

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

func namedCard(t *testing.T, uses, kinds string) *cards.Card {
	t.Helper()
	c, err := cards.Parse([]byte(`{"format":2,"uses":"` + uses + `","id":"named-` + uses + `","name":"Named ` + uses + `","about":"A made-up site.","languages":["en"],"kinds":[` + kinds + `],"private":true,
"addresses":["https://named.test"],"sign_in":{"type":"key"},"pacing":{"gap_ms":500,"per_hour":100,"timeout_ms":5000},"maintainers":["test"]}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A card with uses is added by name with only a key, read by the Newznab or
// UNIT3D code, and says so when the key is missing or refused.
func TestNamedSites(t *testing.T) {
	nz, u3d := namedCard(t, "newznab", `"movie","tv","music"`), namedCard(t, "unit3d", `"movie","tv"`)
	defer cards.UseForTest(map[string]*cards.Card{nz.ID: nz, u3d.ID: u3d})()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api" && r.URL.Query().Get("t") == "caps":
			// Caps answer anyone, as on many indexers.
			_, _ = w.Write([]byte(`<caps><searching><search available="yes" supportedParams="q"/></searching></caps>`))
		case r.URL.Path == "/api" && r.URL.Query().Get("apikey") == "good":
			_, _ = w.Write([]byte(`<rss><channel><item><title>Made Up 2001 1080p</title><link>http://` + r.Host + `/get/1.nzb</link></item></channel></rss>`))
		case r.URL.Path == "/api":
			_, _ = w.Write([]byte(`<error code="100" description="Incorrect user credentials"/>`))
		case r.Header.Get("Authorization") == "Bearer good":
			_, _ = w.Write([]byte(`{"data":[{"attributes":{"name":"Made Up 2001 1080p","download_link":"http://` + r.Host + `/torrent/download/7.rsskey","details_link":"http://` + r.Host + `/torrents/7"}}]}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)

	for _, s := range []struct {
		card                     *cards.Card
		format, protocol, stored string
	}{{nz, "newznab", "usenet", "newznab"}, {u3d, "site", "torrent", "unit3d"}} {
		site, ok := SiteByID(s.card.ID)
		if !ok || site.Uses != s.card.Uses || siteCard(s.card.ID) != nil {
			t.Fatalf("%s: list %+v %v", s.card.ID, site, ok)
		}
		var src domain.Source
		if _, _, err := fill(Input{Name: site.Name, Format: "site", Site: s.card.ID}, &src, true); !errors.Is(err, ErrSiteKey) {
			t.Fatalf("%s: no key: %v", s.card.ID, err)
		}
		src = domain.Source{}
		if _, _, err := fill(Input{Name: site.Name, Format: "site", Site: s.card.ID, APIKey: "good"}, &src, true); err != nil {
			t.Fatalf("%s: add: %v", s.card.ID, err)
		}
		if src.Format != s.format || src.Protocol != s.protocol || src.URL != "https://named.test" || src.Extra[extraSiteKind] != s.card.ID {
			t.Fatalf("%s: saved %+v", s.card.ID, src)
		}
		cfg := Config{Site: s.card.ID, Named: namedSite(s.card.ID), URL: srv.URL, Format: src.Format, Protocol: src.Protocol, AllowLocal: true, APIKey: "good"}
		if n, err := New(cfg).Test(context.Background()); err != nil || n != 1 {
			t.Fatalf("%s: test %d %v", s.card.ID, n, err)
		}
		items, err := New(cfg).Search(context.Background(), Query{Title: "Made Up", Year: 2001})
		if err != nil || len(items) != 1 || items[0].Protocol != s.protocol {
			t.Fatalf("%s: search %+v %v", s.card.ID, items, err)
		}
		cfg.APIKey = "bad"
		_, err = New(cfg).Test(context.Background())
		if err == nil || !strings.Contains(Explain(err), "Key or password refused") {
			t.Fatalf("%s: refused: %v / %s", s.card.ID, err, Explain(err))
		}
	}

	for name, js := range map[string]string{
		"format 1 with uses": `"format":1,"uses":"newznab"`,
		"unknown reader":     `"format":2,"uses":"gazelle"`,
		"format 2 alone":     `"format":2`,
	} {
		if _, err := cards.Parse([]byte(`{` + js + `,"id":"x","name":"X","about":"x","languages":["en"],"kinds":["movie"],"addresses":["https://x.test"],"sign_in":{"type":"key"},"pacing":{"gap_ms":500,"per_hour":1,"timeout_ms":5000},"maintainers":["t"]}`)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
