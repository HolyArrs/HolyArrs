package sources

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A Source may answer with a link that names no server (RundfunkArr does, #2164):
// it is read from the Source's own address, as Sonarr does, and never carries the key.
func TestRelativeReleaseLinkComesFromTheSource(t *testing.T) {
	cases := []struct{ sent, want string }{
		{"/api/newznab/nzb?u=a%2Fb&amp;x=1", "HOST/api/newznab/nzb?u=a%2Fb&x=1"},
		{"nzb?id=2", "HOST/sub/nzb?id=2"},
		{" /trimmed ", "HOST/trimmed"},
		{"?id=3", "HOST/sub/api?id=3"},
		{"//other.example/f.nzb", "http://other.example/f.nzb"},
		{"https://other.example/a b?x=%2F", "https://other.example/a b?x=%2F"},
		{"magnet:?xt=urn:btih:abc", "magnet:?xt=urn:btih:abc"},
	}
	feed := `<rss><channel>`
	for _, c := range cases {
		feed += `<item><title>t</title><enclosure url="` + c.sent + `" type="application/x-nzb"/></item>`
	}
	feed += `<item><title>t</title><link>/from-link</link></item></channel></rss>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(`<caps><searching><search available="yes" supportedParams="q"/></searching></caps>`))
			return
		}
		_, _ = w.Write([]byte(feed))
	}))
	defer srv.Close()

	check := func(name string, got []Item, err error) {
		t.Helper()
		if err != nil || len(got) != len(cases)+1 {
			t.Fatalf("%s: %d items, %v", name, len(got), err)
		}
		want := append(cases[:len(cases):len(cases)], struct{ sent, want string }{"/from-link", "HOST/from-link"})
		for n, c := range want {
			w := c.want
			if len(w) > 4 && w[:4] == "HOST" {
				w = srv.URL + w[4:]
			}
			if got[n].Link != w {
				t.Errorf("%s: %q gave %q, want %q", name, c.sent, got[n].Link, w)
			}
		}
	}
	allow := func(net.IP) bool { return true }
	for _, format := range []string{"newznab", "rss"} {
		c := New(Config{URL: srv.URL + "/sub/api", Format: format, APIKey: "k9", AllowAddr: allow})
		got, err := c.Feed(context.Background(), nil)
		check(format+" feed", got, err)
		if format == "newznab" {
			got, err = c.Search(context.Background(), Query{Title: "t"})
			check(format+" search", got, err)
		}
	}
}
