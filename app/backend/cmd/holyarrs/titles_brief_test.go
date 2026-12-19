package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestTitlesBriefConditionalReadSkipsBuilding(t *testing.T) {
	_, store, queue := setup(t)
	a := buildHandlers(services{Store: store, Queue: queue})
	h := routes(a, config{})

	if err := seedCombinedScale(t, store, combinedShape{Movies: 2, Shows: 1, EpisodesPerShow: 2, Feeds: 1}, "http://example.invalid", t.TempDir()); err != nil {
		t.Fatal(err)
	}

	getBrief := func(ctx context.Context, ifNoneMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/titles?brief=1", nil).WithContext(ctx)
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	first := getBrief(t.Context(), "")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" {
		t.Fatalf("first GET = %d, ETag %q", first.Code, tag)
	}

	// Bookkeeping writes must not invalidate the early HomeTag check.
	if err := store.WriteBookkeeping(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO jobs (created_at,created_by,updated_at,updated_by,kind,run_after,asked_by)
			VALUES ('2026-01-01','{}','2026-01-01','{}','fixture','2026-01-01','{}')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteCore(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO known_places (user_key, ip_key, last_at) VALUES ('name:alice', 'ip:203.0.113.10', '2026-01-01T00:00:00Z')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	db := store.Read()
	var conns []*sql.Conn
	for range db.Stats().MaxOpenConnections {
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, conn)
	}
	release := func() {
		for _, c := range conns {
			_ = c.Close()
		}
		conns = nil
	}
	defer release()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	cached := getBrief(ctx, tag)
	if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 || ctx.Err() != nil {
		t.Fatalf("conditional GET = %d, len=%d, ctx=%v", cached.Code, cached.Body.Len(), ctx.Err())
	}
	release()

	// Unrelated ordinary write advances HomeTag, but content-hash 304 fallback still returns 304.
	if err := store.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO jobs (created_at,created_by,updated_at,updated_by,kind,run_after,asked_by)
			VALUES ('2026-01-01','{}','2026-01-01','{}','fixture','2026-01-01','{}')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	fallback := getBrief(t.Context(), tag)
	if fallback.Code != http.StatusNotModified {
		t.Fatalf("content-hash fallback = %d, want 304", fallback.Code)
	}

	// Updating a title's name changes the payload and returns 200 with a new ETag.
	if err := store.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE titles SET name = 'Renamed Title' WHERE id = (SELECT id FROM titles LIMIT 1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	changed := getBrief(t.Context(), tag)
	if changed.Code != http.StatusOK || changed.Header().Get("ETag") == tag {
		t.Fatalf("after title rename = %d, ETag=%q", changed.Code, changed.Header().Get("ETag"))
	}
}
