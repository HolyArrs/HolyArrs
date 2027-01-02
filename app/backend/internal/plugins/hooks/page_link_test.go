package hooks

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// A plugin's card, on Home or a title page, links only to the plugin pages the
// person looking may open, and keeps its row either way.
func TestCardLinksOnlyToPagesThePersonMayOpen(t *testing.T) {
	grants := map[string][]string{
		"fit":   {"pages.add", "pages.home-widget", "pages.title-section"},
		"other": {"pages.add"},
	}
	g := newRig(t, grants)
	open := map[string]string{"admins": "admins", "all": "everyone", "kids": "everyone"}
	g.h.Access = func(_, page string) (string, bool) { return open[page], page == "kids" }

	links := []string{
		"/add-ons/fit/own", "/add-ons/fit/admins", "/add-ons/fit/all", "/add-ons/fit/kids",
		"/plugins/fit/own", "/add-ons/fit/own/", "/add-ons/fit/own?title_id=4&kind=movie",
		"/add-ons/other/own", "/add-ons/fit/gone", "/library/movies", "/add-ons/themes",
	}
	card := Card{Title: "Quality"}
	for _, l := range links {
		card.Rows = append(card.Rows, CardRow{Value: "12", Text: l, Sub: "files", Link: l})
	}
	raw, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	stub(t, g.h.Reg.Broker, "fit", Sections, func(Job) Answer { return Answer{Data: raw} })
	if w := g.do(plug("fit"), "PUT", "/api/v1/plugin-hooks/home-widget", string(raw)); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	for id, pages := range map[string]string{
		"fit":   `[{"id":"own","title":"Own","file":"own.html"},{"id":"admins","title":"Admins","file":"a.html"},{"id":"all","title":"All","file":"b.html"},{"id":"kids","title":"Kids","file":"c.html"}]`,
		"other": `[{"id":"own","title":"Own","file":"own.html"}]`,
	} {
		if w := g.do(plug(id), "PUT", "/api/v1/plugin-hooks/pages", pages); w.Code != http.StatusNoContent {
			t.Fatal(w.Code, w.Body)
		}
	}

	check := func(name string, who *webserver.Caller, want ...string) {
		t.Helper()
		linked := map[string]bool{"/library/movies": true, "/add-ons/themes": true}
		for _, l := range want {
			linked[l] = true
		}
		for _, at := range []string{"/api/v1/plugin-widgets", "/api/v1/titles/4/plugin-sections"} {
			var out struct{ Widgets, Sections []Widget }
			w := g.do(who, "GET", at, "")
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatalf("%s: %v %s", at, err, w.Body)
			}
			cards := append(out.Widgets, out.Sections...)
			if len(cards) != 1 || len(cards[0].Rows) != len(links) {
				t.Fatalf("%s %s: a card or row is missing: %s", name, at, w.Body)
			}
			for i, r := range cards[0].Rows {
				link := ""
				if linked[links[i]] {
					link = links[i]
				}
				if r.Link != link {
					t.Errorf("%s %s: %s links to %q, want %q", name, at, links[i], r.Link, link)
				}
				if r.Value != "12" || r.Text != links[i] || r.Sub != "files" {
					t.Errorf("%s %s: the row changed: %+v", name, at, r)
				}
			}
		}
	}
	member := &webserver.Caller{Via: "session", UserID: 3, Role: webserver.RoleMember}
	mine := []string{"/add-ons/fit/own", "/plugins/fit/own", "/add-ons/fit/own/", "/add-ons/fit/own?title_id=4&kind=movie"}
	everything := append([]string{"/add-ons/fit/admins", "/add-ons/fit/all", "/add-ons/fit/kids", "/add-ons/other/own"}, mine...)

	check("member", member, "/add-ons/fit/all", "/add-ons/fit/kids")
	check("kid", &webserver.Caller{Via: "session", UserID: 4, Role: webserver.RoleMember, MaxRating: "PG"}, "/add-ons/fit/kids")
	check("admin", &webserver.Caller{Via: "session", UserID: 2, Role: webserver.RoleAdmin}, "/add-ons/fit/admins", "/add-ons/fit/all", "/add-ons/fit/kids")
	// The owner comes last: what the others were shown took nothing off the stored card.
	check("owner", owner, everything...)

	// The choice counts when the card is shown, not when the plugin sent it.
	open["own"] = "everyone"
	check("member let in", member, append([]string{"/add-ons/fit/all", "/add-ons/fit/kids", "/add-ons/other/own"}, mine...)...)
	delete(open, "own")
	check("member shut out again", member, "/add-ons/fit/all", "/add-ons/fit/kids")
	grants["other"] = nil
	check("owner, the other plugin lost its pages", owner, append([]string{"/add-ons/fit/admins", "/add-ons/fit/all", "/add-ons/fit/kids"}, mine...)...)
}
