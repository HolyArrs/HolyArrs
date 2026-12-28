package hooks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// An open page keeps its address: the app's page renews it for the person who
// opened it, also after their device slept past its life, and for nobody else.
func TestPageLinkIsKeptWhileOpen(t *testing.T) {
	g := newRig(t, map[string][]string{"player": {"pages.add"}})
	stub(t, g.h.Reg.Broker, "player", Pages, func(Job) Answer {
		raw, _ := json.Marshal(FeedAnswer{Status: 200, Body: []byte("x")})
		return Answer{Data: raw}
	})
	if w := g.do(plug("player"), "PUT", "/api/v1/plugin-hooks/pages", `[{"id":"p","title":"P","file":"p.html"},{"id":"q","title":"Q","file":"q.html"}]`); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	allow := "everyone"
	g.h.Access = func(string, string) (string, bool) { return allow, false }
	in := map[int64]bool{5: true, 6: true}
	g.h.Viewer = func(r *http.Request) func() (webserver.Caller, bool) {
		who, _ := webserver.From(r.Context())
		return func() (webserver.Caller, bool) { return who, in[who.UserID] }
	}
	var passed time.Duration
	start := time.Now()
	g.h.pageToks.now = func() time.Time { return start.Add(passed) }
	member := &webserver.Caller{Via: "session", UserID: 5, Role: webserver.RoleMember}
	other := &webserver.Caller{Via: "session", UserID: 6, Role: webserver.RoleMember}
	open := func(who *webserver.Caller) string {
		t.Helper()
		var out struct{ URL string }
		w := g.do(who, "POST", "/api/v1/plugin-pages/player/p/open", "")
		if _ = json.Unmarshal(w.Body.Bytes(), &out); out.URL == "" {
			t.Fatalf("open: %d %s", w.Code, w.Body)
		}
		return out.URL
	}
	url := open(member)
	keep := func(what string, who *webserver.Caller, pg, link string, want bool) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"keep": link})
		w := g.do(who, "POST", "/api/v1/plugin-pages/player/"+pg+"/open", string(body))
		if (w.Code == http.StatusOK) != want || (want && !strings.Contains(w.Body.String(), `"url":"`+link+`"`)) {
			t.Errorf("%s: keep answered %d %s, want kept %v", what, w.Code, w.Body, want)
		}
	}
	load := func(what string, want bool) {
		t.Helper()
		w := httptest.NewRecorder()
		g.mux.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if (w.Code == http.StatusOK) != want {
			t.Errorf("%s: %d, want loading %v", what, w.Code, want)
		}
	}
	for range 5 {
		passed += 4 * time.Minute
		keep("still open", member, "p", url, true)
	}
	load("twenty minutes open", true)
	passed += time.Hour
	load("asleep for an hour, before renewing", false)
	open(other) // another open tidies old links away
	keep("somebody else", other, "p", url, false)
	keep("the owner, who did not open it", owner, "p", url, false)
	keep("for another page", member, "q", url, false)
	keep("no such link", member, "p", "/api/v1/plugin-page-files/hms_NOPE/p.html", false)
	keep("not a link", member, "p", "x", false)
	load("after everybody else asked", false)
	keep("woke up", member, "p", url, true)
	load("after waking up", true)

	allow = "admins"
	keep("no longer let in", member, "p", url, false)
	allow = "everyone"
	in[5] = false
	keep("signed out", member, "p", url, false)
	in[5] = true
	passed += streamLife + time.Second
	load("closed, ten minutes on", false)
	passed += pageWake
	open(other)
	keep("closed for more than a day", member, "p", url, false)
}

// Kept links are capped per person, the least recently renewed going first.
func TestPageLinksAreCappedPerPerson(t *testing.T) {
	s := newStreams()
	s.wake = pageWake
	var passed time.Duration
	start := time.Now()
	s.now = func() time.Time { return start.Add(passed) }
	add := func(person int64) string {
		passed += time.Second
		tok, _ := s.add(stream{plugin: "p", ref: "p", person: person})
		return tok
	}
	other, first, second := add(6), add(5), add(5)
	passed += time.Second
	s.renew(first)
	for range pageLinks - 1 {
		add(5)
	}
	for tok, want := range map[string]bool{other: true, first: true, second: false} {
		if _, ok := s.ended(tok); ok != want {
			t.Errorf("kept %v, want %v", ok, want)
		}
	}
	if len(s.m) != pageLinks+1 {
		t.Errorf("%d links kept", len(s.m))
	}
}
