package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// route: GET /api/v1/titles
// The brief list carries the same titles, names, posters, dates and slot
// states as the full list, in the same order, and nothing else.
func TestTitlesBriefMatchesFull(t *testing.T) {
	t.Parallel()
	srv, _, _ := setup(t)
	do(t, "POST", srv.URL+"/api/v1/titles", `{"id":"tmdb:693134"}`, 201)
	var full struct {
		Titles []TitleView `json:"titles"`
	}
	var brief struct {
		Titles []mediafiles.TitleBrief `json:"titles"`
	}
	fullRaw := do(t, "GET", srv.URL+"/api/v1/titles", "", 200)
	briefRaw := do(t, "GET", srv.URL+"/api/v1/titles?brief=1", "", 200)
	if err := json.Unmarshal(fullRaw, &full); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(briefRaw, &brief); err != nil {
		t.Fatal(err)
	}
	if len(brief.Titles) != len(full.Titles) || len(full.Titles) == 0 {
		t.Fatalf("brief %d titles, full %d", len(brief.Titles), len(full.Titles))
	}
	for i, f := range full.Titles {
		b := brief.Titles[i]
		if b.ID != f.ID || b.Kind != f.Kind || b.Name != f.Name || !slices.Equal(b.Artwork, f.Artwork) {
			t.Fatalf("title %d: brief %+v, full id %d %s %q %v", i, b, f.ID, f.Kind, f.Name, f.Artwork)
		}
		sameDate := func(a, b *time.Time) bool { return (a == nil) == (b == nil) && (a == nil || a.Equal(*b)) }
		if !sameDate(b.CinemaDate, f.CinemaDate) || !sameDate(b.DigitalDate, f.DigitalDate) || !sameDate(b.PhysicalDate, f.PhysicalDate) {
			t.Fatalf("title %d dates: brief %v %v %v, full %v %v %v", i, b.CinemaDate, b.DigitalDate, b.PhysicalDate, f.CinemaDate, f.DigitalDate, f.PhysicalDate)
		}
		var states []string
		for _, s := range f.Slots {
			states = append(states, s.State)
		}
		var got []string
		for _, s := range b.Slots {
			got = append(got, s.State)
		}
		if !slices.Equal(got, states) {
			t.Fatalf("title %d slot states: brief %v, full %v", i, got, states)
		}
	}
	var keys []map[string]json.RawMessage
	var wrap struct {
		Titles json.RawMessage `json:"titles"`
	}
	_ = json.Unmarshal(briefRaw, &wrap)
	_ = json.Unmarshal(wrap.Titles, &keys)
	for _, k := range keys {
		if _, ok := k["versions"]; ok {
			t.Fatal("brief list carries versions")
		}
	}
	if len(briefRaw) >= len(fullRaw) {
		t.Fatalf("brief %d bytes, full %d", len(briefRaw), len(fullRaw))
	}
	// Its own ETag answers 304 like the full list's.
	resp, err := http.Get(srv.URL + "/api/v1/titles?brief=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if tag := resp.Header.Get("ETag"); tag != "" {
		req, _ := http.NewRequest("GET", srv.URL+"/api/v1/titles?brief=1", nil)
		req.Header.Set("If-None-Match", tag)
		again, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		again.Body.Close()
		if again.StatusCode != http.StatusNotModified {
			t.Fatalf("If-None-Match: %d, want 304", again.StatusCode)
		}
	}
}

// route: GET /api/v1/titles
func TestTitlesBriefIDsAndRecent(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	q := jobs.New(s, jobs.Options{})
	tmdb := &fakeShowSource{shows: map[string]metadata.Show{"tmdb:100": apiShow("tmdb", "100")}}
	lib := &library.Service{Store: s, Queue: q, Shows: metadata.ShowSources{"tmdb": tmdb}}
	srv := httptest.NewServer(routes(buildHandlers(services{Store: s, Queue: q, Library: lib, Metadata: metadata.Lab()}), config{}))
	t.Cleanup(srv.Close)
	do(t, "POST", srv.URL+"/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"movie","label":"Movies"}`, t.TempDir()), 201)
	do(t, "POST", srv.URL+"/api/v1/library-folders", fmt.Sprintf(`{"path":%q,"kind":"show","label":"Shows"}`, t.TempDir()), 201)
	var first, second struct {
		Title TitleView `json:"title"`
	}
	if err := json.Unmarshal(do(t, "POST", srv.URL+"/api/v1/titles", `{"id":"tmdb:693134"}`, 201), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(do(t, "POST", srv.URL+"/api/v1/shows", `{"id":"tmdb:100"}`, 201), &second); err != nil {
		t.Fatal(err)
	}
	id1, id2 := first.Title.ID, second.Title.ID

	var byIDs struct {
		Titles []mediafiles.TitleBrief `json:"titles"`
	}
	raw := do(t, "GET", srv.URL+"/api/v1/titles?brief=1&ids="+strconv.FormatInt(id1, 10)+","+strconv.FormatInt(id1, 10), "", 200)
	if err := json.Unmarshal(raw, &byIDs); err != nil {
		t.Fatal(err)
	}
	if len(byIDs.Titles) != 1 || byIDs.Titles[0].ID != id1 {
		t.Fatalf("brief ids returned %+v, want only %d", byIDs.Titles, id1)
	}
	if len(byIDs.Titles[0].Slots) == 0 {
		t.Fatalf("expected movie slots for %d, got none", id1)
	}

	var recent struct {
		Titles []mediafiles.TitleBrief `json:"titles"`
	}
	recURL := srv.URL + "/api/v1/titles?brief=1&recent=1&kind=movie"
	recRaw := do(t, "GET", recURL, "", 200)
	if err := json.Unmarshal(recRaw, &recent); err != nil {
		t.Fatal(err)
	}
	if len(recent.Titles) != 1 || recent.Titles[0].ID != id1 {
		t.Fatalf("brief recent=1&kind=movie returned %+v, want id %d", recent.Titles, id1)
	}
	recAllRaw := do(t, "GET", srv.URL+"/api/v1/titles?brief=1&recent=1", "", 200)
	if err := json.Unmarshal(recAllRaw, &recent); err != nil {
		t.Fatal(err)
	}
	if len(recent.Titles) != 1 || recent.Titles[0].ID != max(id1, id2) {
		t.Fatalf("brief recent=1 returned %+v, want id %d", recent.Titles, max(id1, id2))
	}

	resp, err := http.Get(recURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if tag := resp.Header.Get("ETag"); tag != "" {
		req, _ := http.NewRequest("GET", recURL, nil)
		req.Header.Set("If-None-Match", tag)
		again, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		again.Body.Close()
		if again.StatusCode != http.StatusNotModified {
			t.Fatalf("recent If-None-Match: %d, want 304", again.StatusCode)
		}
	}

	tooMany := make([]string, 501)
	for i := range tooMany {
		tooMany[i] = strconv.Itoa(i + 1)
	}
	for _, bad := range []string{
		"/api/v1/titles?brief=1&ids=",
		"/api/v1/titles?brief=1&ids=abc",
		"/api/v1/titles?brief=1&ids=0",
		"/api/v1/titles?brief=1&ids=" + strings.Join(tooMany, ","),
		"/api/v1/titles?brief=1&recent=0",
		"/api/v1/titles?brief=1&recent=201",
		"/api/v1/titles?brief=1&ids=" + strconv.FormatInt(id1, 10) + "&recent=5",
		"/api/v1/titles?brief=1&ids=" + strconv.FormatInt(id1, 10) + "&q=dune",
		"/api/v1/titles?brief=1&recent=5&q=dune",
	} {
		do(t, "GET", srv.URL+bad, "", 400)
	}
}
