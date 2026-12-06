package hooks

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestWebLinkTable(t *testing.T) {
	long := "https://media.example.com/" + string(make([]byte, 0))
	for len(long) <= webLinkMax {
		long += "a"
	}
	for _, c := range []struct {
		link string
		host string
		port int
		ok   bool
	}{
		{"https://media.example.com/now", "media.example.com", 443, true},
		{"http://media.example.com/", "media.example.com", 80, true},
		{"HTTPS://Media.Example.com/", "Media.Example.com", 443, true},
		{"http://fs.home.arpa:8191/x?y=1#z", "fs.home.arpa", 8191, true},
		{"https://media.example.com#@evil.com", "media.example.com", 443, true},
		{"https://media.example.com?@evil.com", "media.example.com", 443, true},
		{"https://user:pass@media.example.com/", "", 0, false},
		{"https://media.example.com:443@evil.com/", "", 0, false},
		{`https://evil.com\.media.example.com/`, "", 0, false},
		{`https://media.example.com\@evil.com/`, "", 0, false},
		{"https://media.example.com%2F@evil.com", "", 0, false},
		{"https://media.example.com/\tx", "", 0, false},
		{"https://media.example.com:/", "", 0, false},
		{"https://media.example.com:0/", "", 0, false},
		{"https://media.example.com:70000/", "", 0, false},
		{"https://media.example.com:x/", "", 0, false},
		{"javascript:alert(1)", "", 0, false},
		{"data:text/html,hi", "", 0, false},
		{"ftp://media.example.com/", "", 0, false},
		{"//media.example.com/", "", 0, false},
		{"http:///now", "", 0, false},
		{"https:media.example.com", "", 0, false},
		{long, "", 0, false},
	} {
		host, port, ok := WebLink(c.link)
		if ok != c.ok || host != c.host || port != c.port {
			t.Errorf("WebLink(%q) = %q %d %v, want %q %d %v", c.link, host, port, ok, c.host, c.port, c.ok)
		}
	}
}

func TestCardWebsiteLinks(t *testing.T) {
	g := newRig(t, map[string][]string{"srv": {"pages.home-widget"}})
	allowed := map[string]bool{"media.example.com:443": true}
	g.h.SiteOK = func(plugin, host string, port int) bool {
		return plugin == "srv" && allowed[host+":"+itoa(port)]
	}
	put := func(body string) int {
		return g.do(plug("srv"), "PUT", "/api/v1/plugin-hooks/home-widget", body).Code
	}
	if c := put(`{"title":"S","rows":[{"text":"a","link":"https://other.example.com/"}]}`); c != http.StatusBadRequest {
		t.Errorf("website not allowed: %d, want 400", c)
	}
	if c := put(`{"title":"S","rows":[{"text":"a","link":"http://media.example.com:8443/"}]}`); c != http.StatusBadRequest {
		t.Errorf("allowed website on another port: %d, want 400", c)
	}
	if c := put(`{"title":"S","rows":[{"text":"a","link":"javascript:alert(1)"}]}`); c != http.StatusBadRequest {
		t.Errorf("script link: %d, want 400", c)
	}
	if c := put(`{"title":"S","rows":[{"text":"Now on","link":"https://media.example.com/now"},{"text":"Movies","link":"/library/movies"}]}`); c != http.StatusNoContent {
		t.Fatalf("allowed website: %d, want 204", c)
	}
	read := func() []CardRow {
		w := g.do(owner, "GET", "/api/v1/plugin-widgets", "")
		var out struct{ Widgets []Widget }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Widgets) != 1 {
			t.Fatalf("widgets %s", w.Body)
		}
		return out.Widgets[0].Rows
	}
	if r := read(); r[0].Link != "https://media.example.com/now" || r[1].Link != "/library/movies" {
		t.Fatalf("links: %+v", r)
	}
	delete(allowed, "media.example.com:443") // the owner takes the website away
	if r := read(); r[0].Link != "" || r[0].Text != "Now on" || r[1].Link != "/library/movies" {
		t.Errorf("after removal: %+v", r)
	}
	allowed["media.example.com:443"] = true // allowed again: the stored card was kept
	if r := read(); r[0].Link != "https://media.example.com/now" {
		t.Errorf("after allowing again: %+v", r[0])
	}
	g.h.SiteOK = nil // nothing wired: pages only
	if r := read(); r[0].Link != "" || r[1].Link != "/library/movies" {
		t.Errorf("no SiteOK: %+v", r)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
