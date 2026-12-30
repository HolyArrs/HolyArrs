package requests

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func TestWithOpenAsksMatchesSingleAndPlans(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		stmts := []string{
			`INSERT INTO users (id, created_at, created_by, updated_at, updated_by, name, role, password_hash) VALUES (1, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'owner', 'owner', 'x')`,
			`INSERT INTO users (id, created_at, created_by, updated_at, updated_by, name, role, password_hash) VALUES (2, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'ana', 'member', 'x')`,
			// Plain open movie ask
			`INSERT INTO asks (id, created_at, created_by, updated_at, updated_by, kind, name, tmdb_id, four_k, quality_extra, state, asked_by, asked_at, source_ids, seasons, albums) VALUES (10, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'movie', 'Movie A', '100', 0, 0, 'asked', 2, '2026-01-01T00:00:00Z', '{"tmdb":"100"}', '[]', '[]')`,
			`INSERT INTO ask_people (ask_id, user_id, asked_at) VALUES (10, 2, '2026-01-01T00:00:00Z')`,
			// 4K movie ask (must not be returned by non-4K batch)
			`INSERT INTO asks (id, created_at, created_by, updated_at, updated_by, kind, name, tmdb_id, four_k, quality_extra, state, asked_by, asked_at, source_ids, seasons, albums) VALUES (11, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'movie', 'Movie B', '200', 1, 0, 'asked', 1, '2026-01-01T00:00:00Z', '{"tmdb":"200"}', '[]', '[]')`,
			`INSERT INTO ask_people (ask_id, user_id, asked_at) VALUES (11, 1, '2026-01-01T00:00:00Z')`,
			// Two open show asks for the same TMDB id; oldest (20) must win.
			`INSERT INTO asks (id, created_at, created_by, updated_at, updated_by, kind, name, tmdb_id, four_k, quality_extra, state, asked_by, asked_at, source_ids, seasons, albums) VALUES (20, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', 'show', 'Show A', '300', 0, 0, 'asked', 1, '2026-01-01T00:00:00Z', '{"tmdb":"300"}', '[1,2]', '[]')`,
			`INSERT INTO asks (id, created_at, created_by, updated_at, updated_by, kind, name, tmdb_id, four_k, quality_extra, state, asked_by, asked_at, source_ids, seasons, albums) VALUES (21, '2026-01-02T00:00:00Z', '{}', '2026-01-02T00:00:00Z', '{}', 'show', 'Show A', '300', 0, 0, 'approved', 1, '2026-01-02T00:00:00Z', '{"tmdb":"300"}', '[3]', '[]')`,
			`INSERT INTO ask_people (ask_id, user_id, asked_at) VALUES (20, 1, '2026-01-01T00:00:00Z'), (20, 2, '2026-01-01T00:00:00Z')`,
		}
		for _, q := range stmts {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	bCtx, err := WithOpenAsks(ctx, s.Read(), []string{"100", "200", "999"}, []string{"300", "888"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tmdb  string
		fourK bool
	}{
		{"100", false}, {"200", false}, {"200", true}, {"999", false},
	} {
		want, err := OpenMovieAsk(ctx, s.Read(), tc.tmdb, 2, tc.fourK)
		if err != nil {
			t.Fatal(err)
		}
		got, err := OpenMovieAsk(bCtx, s.Read(), tc.tmdb, 2, tc.fourK)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("movie %s fourK=%v: got=%+v want=%+v", tc.tmdb, tc.fourK, got, want)
		}
	}
	for _, tmdb := range []string{"300", "888"} {
		ids := map[string]string{"tmdb": tmdb}
		want, err := OpenShowAsk(ctx, s.Read(), ids, 2)
		if err != nil {
			t.Fatal(err)
		}
		got, err := OpenShowAsk(bCtx, s.Read(), ids, 2)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("show %s: got=%+v want=%+v", tmdb, got, want)
		}
	}
	// Multi-ID lookup falls back cleanly to SQL.
	multi, err := OpenShowAsk(bCtx, s.Read(), map[string]string{"tmdb": "300", "tvdb": "123"}, 2)
	if err != nil || multi == nil || multi.ID != 20 {
		t.Fatalf("multi-id show lookup: %+v %v", multi, err)
	}

	// Verify EXPLAIN QUERY PLAN uses indexes.
	plan := func(sqlText string, args ...any) string {
		t.Helper()
		rows, err := s.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+sqlText, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var sb strings.Builder
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			sb.WriteString(detail)
			sb.WriteByte('\n')
		}
		return sb.String()
	}
	pm := plan(openMovieAsksBatchSQL, 2, `["100","200"]`)
	if !strings.Contains(pm, "asks_one_open") {
		t.Errorf("openMovieAsksBatchSQL plan missing asks_one_open:\n%s", pm)
	}
	ps := plan(openShowAsksBatchSQL, 2, `["300"]`)
	if !strings.Contains(ps, "asks_state") {
		t.Errorf("openShowAsksBatchSQL plan missing asks_state:\n%s", ps)
	}
}
