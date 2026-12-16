package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTitlesConditionalReadSurvivesBookkeeping(t *testing.T) {
	_, store, queue := setup(t)
	a := buildHandlers(services{Store: store, Queue: queue})
	h := routes(a, config{})

	if err := seedCombinedScale(t, store, combinedShape{Movies: 2, Shows: 2, EpisodesPerShow: 2, Feeds: 1}, "http://example.invalid", t.TempDir()); err != nil {
		t.Fatal(err)
	}

	paths := []string{
		"/api/v1/titles?kind=show",
		"/api/v1/titles",
		"/api/v1/titles?kind=show&grid=1",
	}
	tags := make(map[string]string, len(paths))
	for _, p := range paths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		tag := rec.Header().Get("ETag")
		if rec.Code != http.StatusOK || tag == "" {
			t.Fatalf("GET %s = %d, ETag %q", p, rec.Code, tag)
		}
		tags[p] = tag
	}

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
	for range db.Stats().MaxOpenConnections {
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
	}

	for _, p := range paths {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		req := httptest.NewRequest(http.MethodGet, p, nil).WithContext(ctx)
		req.Header.Set("If-None-Match", tags[p])
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		ctxErr := ctx.Err()
		cancel()
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 || ctxErr != nil {
			t.Fatalf("conditional GET %s = %d, len=%d, ctx=%v", p, rec.Code, rec.Body.Len(), ctxErr)
		}
	}
}

func TestTitlesConditionalReadChosenSlotUsesMainTag(t *testing.T) {
	_, store, queue := setup(t)
	a := buildHandlers(services{Store: store, Queue: queue})
	h := routes(a, config{})

	if err := seedCombinedScale(t, store, combinedShape{Movies: 1, Shows: 1, EpisodesPerShow: 2, Feeds: 1}, "http://example.invalid", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE slots SET state = 'chosen' WHERE id = (
			SELECT s.id FROM slots s JOIN items i ON i.id = s.item_id JOIN titles t ON t.id = i.title_id WHERE t.kind = 'movie' LIMIT 1
		)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	get := func(ctx context.Context, ifNoneMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/titles", nil).WithContext(ctx)
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	first := get(t.Context(), "")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" {
		t.Fatalf("first GET = %d, ETag %q", first.Code, tag)
	}

	exhaust := func() func() {
		db := store.Read()
		var conns []*sql.Conn
		for range db.Stats().MaxOpenConnections {
			conn, err := db.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			conns = append(conns, conn)
		}
		return func() {
			for _, c := range conns {
				_ = c.Close()
			}
		}
	}

	// Before any write, the MainTag early check still returns 304 without DB reads.
	release := exhaust()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	cached := get(ctx, tag)
	ctxErr := ctx.Err()
	cancel()
	release()
	if cached.Code != http.StatusNotModified || ctxErr != nil {
		t.Fatalf("quiet conditional GET = %d, ctx=%v", cached.Code, ctxErr)
	}

	// A jobs bookkeeping write advances MainTag while preserving HomeTag.
	// Because the reply contains a chosen slot, it must NOT short-circuit on HomeTag.
	if err := store.WriteBookkeeping(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO jobs (created_at,created_by,updated_at,updated_by,kind,run_after,asked_by)
			VALUES ('2026-01-01','{}','2026-01-01','{}','fixture','2026-01-01','{}')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	release = exhaust()
	ctx2, cancel2 := context.WithTimeout(t.Context(), 100*time.Millisecond)
	missed := get(ctx2, tag)
	ctx2Err := ctx2.Err()
	cancel2()
	release()
	if missed.Code == http.StatusNotModified && ctx2Err == nil {
		t.Fatalf("chosen-slot reply must not short-circuit on HomeTag after MainTag changed")
	}

	// With read connections available, it rebuilds and returns content-hash 304.
	rebuilt := get(t.Context(), tag)
	if rebuilt.Code != http.StatusNotModified {
		t.Fatalf("rebuilt conditional GET = %d, want 304", rebuilt.Code)
	}
}
