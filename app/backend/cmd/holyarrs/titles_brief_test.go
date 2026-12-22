package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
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
// Conditional GETs for brief, full, show and grid title lists answer 304
// before reading titles, including after known_places and jobs writes.
func TestTitlesEarly304IgnoresBookkeeping(t *testing.T) {
	t.Parallel()
	srv, store, _ := setup(t)
	do(t, "POST", srv.URL+"/api/v1/titles", `{"id":"tmdb:693134"}`, 201)
	paths := []string{
		"/api/v1/titles?brief=1",
		"/api/v1/titles",
		"/api/v1/titles?kind=show",
		"/api/v1/titles?grid=1",
	}
	tags := make(map[string]string, len(paths))
	for _, p := range paths {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", p, resp.StatusCode)
		}
		tag := resp.Header.Get("ETag")
		if tag == "" {
			t.Fatalf("%s: missing ETag", p)
		}
		tags[p] = tag
	}
	homeBefore := store.HomeTag()
	mainBefore := store.MainTag()
	// Bookkeeping writes to known_places and jobs must not force a rebuild.
	if err := store.WriteCore(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO known_places(user_key, ip_key, last_at) VALUES ('name:test', 'ip:203.0.113.10', '2026-01-01T00:00:00Z')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteBookkeeping(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO jobs(created_at,created_by,updated_at,updated_by,kind,run_after,asked_by) VALUES ('2026-01-01','{}','2026-01-01','{}','fixture','2026-01-01','{}')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if store.MainTag() == mainBefore {
		t.Fatal("bookkeeping writes did not advance MainTag")
	}
	if got := store.HomeTag(); got != homeBefore {
		t.Fatalf("bookkeeping writes invalidated HomeTag: got %q, want %q", got, homeBefore)
	}
	// Close the read pool to prove 304 returns before querying SQLite.
	if err := store.Read().Close(); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		req, _ := http.NewRequest("GET", srv.URL+p, nil)
		req.Header.Set("If-None-Match", tags[p])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotModified {
			t.Fatalf("%s with If-None-Match after bookkeeping: status %d, want 304", p, resp.StatusCode)
		}
	}
}
