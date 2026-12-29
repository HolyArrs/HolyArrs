package requests

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

func TestAskCountsAndViewsPageParity(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	now := r.clock
	recent := now.Add(-time.Minute).UTC().Format(time.RFC3339)
	old := now.Add(-approveAddLimit - time.Minute).UTC().Format(time.RFC3339)

	// Seed a removed title so an approved ask pointing to it counts as failed.
	pinExec(t, r, `INSERT INTO titles (id, created_at, created_by, updated_at, updated_by, kind, name, sort_name, year, source_ids, metadata_source, why_added, state)
		VALUES (900, ?, '{}', ?, '{}', 'movie', 'Gone Movie', 'gone movie', 2020, '{"tmdb":"999900"}', 'tmdb', 'import', 'removed')`, pinNow, pinNow)

	seed := func(id int64, kind, tmdb, state string, titleID any, decidedBy any, decidedAt any, askedAt string) {
		pinExec(t, r, `INSERT INTO asks (id, created_at, created_by, updated_at, updated_by, kind, tmdb_id, ref, source_ids, name, state, asked_by, asked_at, decided_by, decided_at, title_id)
			VALUES (?, ?, '{}', ?, '{}', ?, ?, ?, '{}', ?, ?, ?, ?, ?, ?, ?)`,
			id, pinNow, pinNow, kind, tmdb, "tmdb:"+tmdb, "Ask "+tmdb, state, r.ana.UserID, askedAt, decidedBy, decidedAt, titleID)
		pinExec(t, r, `INSERT INTO ask_people (ask_id, user_id, asked_at) VALUES (?, ?, ?)`, id, r.ana.UserID, askedAt)
	}

	seed(1, "movie", "101", "asked", nil, nil, nil, "2026-10-13T12:00:01Z")
	seed(2, "movie", "102", "approved", nil, r.luis.UserID, recent, "2026-10-13T12:00:02Z") // still adding: not failed
	seed(3, "movie", "103", "approved", nil, r.luis.UserID, old, "2026-10-13T12:00:03Z")    // timed out (non-nano RFC3339): failed
	seed(4, "movie", "104", "approved", nil, r.luis.UserID, nil, "2026-10-13T12:00:04Z")    // null decided_at: failed
	seed(5, "show", "105", "approved", 900, r.luis.UserID, recent, "2026-10-13T12:00:05Z")  // removed title: failed
	seed(6, "movie", "106", "available", nil, r.luis.UserID, old, "2026-10-13T12:00:06Z")   // done
	seed(7, "show", "107", "turned_down", nil, r.luis.UserID, old, "2026-10-13T12:00:07Z")  // done + turned_down
	seed(8, "movie", "108", "approved", nil, r.luis.UserID, old, "2026-10-13T12:00:08Z")    // second person's failed
	pinExec(t, r, `DELETE FROM ask_people WHERE ask_id = 8 AND user_id = ?`, r.ana.UserID)
	pinExec(t, r, `INSERT INTO ask_people (ask_id, user_id, asked_at) VALUES (8, ?, '2026-10-13T12:00:08Z')`, r.bo.UserID)

	h := &AskHandlers{Svc: r.svc, Store: r.st, Person: func(*http.Request) Person { return r.ana }}
	check := func(name, query string, wantTotal int, wantCounts map[string]int, wantIDs []int64, asMember bool) {
		t.Helper()
		rec, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/asks?"+query, nil)
		if asMember {
			req = req.WithContext(webserver.ContextWith(req.Context(), webserver.Caller{Role: "member"}))
		}
		h.listAsks(rec, req)
		var out struct {
			Asks   []View         `json:"asks"`
			Counts map[string]int `json:"counts"`
			Total  int            `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: unmarshal: %v (%s)", name, err, rec.Body.String())
		}
		if out.Total != wantTotal {
			t.Fatalf("%s: total=%d want=%d", name, out.Total, wantTotal)
		}
		for k, w := range wantCounts {
			if out.Counts[k] != w {
				t.Errorf("%s: counts[%s]=%d want=%d", name, k, out.Counts[k], w)
			}
		}
		gotIDs := make([]int64, len(out.Asks))
		for i, a := range out.Asks {
			gotIDs[i] = a.ID
		}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Errorf("%s: ids=%v want=%v", name, gotIDs, wantIDs)
		}
		if len(wantIDs) == 0 && !strings.Contains(rec.Body.String(), `"asks":[]`) {
			t.Errorf("%s: expected empty array [], got %s", name, rec.Body.String())
		}
	}

	// Approver sees all 8 asks; asked (1) sorts first, then remaining newest first.
	check("all", "", 8,
		map[string]int{"pending": 1, "processing": 5, "done": 2, "failed": 4, "turned_down": 1},
		[]int64{1, 8, 7, 6, 5, 4, 3, 2}, false)
	check("paged", "limit=2&offset=1", 8,
		map[string]int{"pending": 1, "processing": 5, "done": 2, "failed": 4, "turned_down": 1},
		[]int64{8, 7}, false)
	check("past end", "offset=999", 8,
		map[string]int{"pending": 1, "processing": 5, "done": 2, "failed": 4, "turned_down": 1},
		[]int64{}, false)
	check("negative offset", "limit=2&offset=-5", 8,
		map[string]int{"pending": 1, "processing": 5, "done": 2, "failed": 4, "turned_down": 1},
		[]int64{1, 8}, false)
	check("state approved", "state=approved&limit=2&offset=1", 5,
		map[string]int{"pending": 0, "processing": 5, "done": 0, "failed": 4, "turned_down": 0},
		[]int64{5, 4}, false)
	check("kind show", "kind=show", 2,
		map[string]int{"pending": 0, "processing": 1, "done": 1, "failed": 1, "turned_down": 1},
		[]int64{7, 5}, false)
	check("mine", "mine=1", 7,
		map[string]int{"pending": 1, "processing": 4, "done": 2, "failed": 3, "turned_down": 1},
		[]int64{1, 7, 6, 5, 4, 3, 2}, false)
	check("member", "", 7,
		map[string]int{"pending": 1, "processing": 4, "done": 2, "failed": 3, "turned_down": 1},
		[]int64{1, 7, 6, 5, 4, 3, 2}, true)

	// Hidden kind excludes shows.
	hHidden := &AskHandlers{Svc: r.svc, Store: r.st, Person: func(*http.Request) Person {
		p := r.ana
		p.Hidden = []string{"shows"}
		return p
	}}
	rec, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/asks", nil)
	hHidden.listAsks(rec, req)
	var out struct {
		Total  int            `json:"total"`
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Total != 6 || out.Counts["done"] != 1 || out.Counts["turned_down"] != 0 || out.Counts["failed"] != 3 {
		t.Fatalf("hidden shows: total=%d counts=%v", out.Total, out.Counts)
	}
	_ = ctx
	_ = fmt.Sprint()
}

func TestAskListPaginationQueryPlan(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	explain := func(q string, args ...any) string {
		t.Helper()
		rows, err := r.st.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+q, args...)
		if err != nil {
			t.Fatalf("EXPLAIN %s: %v", q, err)
		}
		defer rows.Close()
		var b strings.Builder
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			b.WriteString(detail + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	countsPlan := explain(askCountsSelectSQL + "1=1")
	if !strings.Contains(countsPlan, "SEARCH t USING INTEGER PRIMARY KEY") {
		t.Fatalf("counts plan unexpected:\n%s", countsPlan)
	}
	pagePlan := explain("SELECT a.id FROM asks a WHERE a.state = ? "+askOrderSQL+" LIMIT ? OFFSET ?", "available", 200, 0)
	if !strings.Contains(pagePlan, "SEARCH a USING INDEX asks_state") {
		t.Fatalf("page plan unexpected:\n%s", pagePlan)
	}
}

func BenchmarkListAsksPage(b *testing.B) {
	ctx := context.Background()
	st, err := database.Open(b.TempDir()+"/test.db", database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	var uid int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRow(`SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&uid); err != nil {
			res, werr := tx.Exec(`INSERT INTO users (created_at, created_by, updated_at, updated_by, name, role, password_hash, perms, removed_at)
				VALUES (?, '{}', ?, '{}', 'bench', 'owner', 'x', '[]', '')`, pinNow, pinNow)
			if werr != nil {
				return werr
			}
			uid, _ = res.LastInsertId()
		}
		for i := 1; i <= 1000; i++ {
			at := fmt.Sprintf("2026-10-13T12:%02d:%02dZ", (i/60)%60, i%60)
			state := "available"
			if i <= 100 {
				state = "asked"
			}
			if _, err := tx.Exec(`INSERT INTO asks (id, created_at, created_by, updated_at, updated_by, kind, tmdb_id, ref, source_ids, name, state, asked_by, asked_at)
				VALUES (?, ?, '{}', ?, '{}', 'movie', ?, ?, '{}', ?, ?, ?, ?)`,
				i, pinNow, pinNow, fmt.Sprint(i), fmt.Sprintf("tmdb:%d", i), fmt.Sprintf("Bench %d", i), state, uid, at); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO ask_people (ask_id, user_id, asked_at) VALUES (?, ?, ?)`, i, uid, at); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	svc := &Service{Store: st, Now: func() time.Time { return time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC) }}
	h := &AskHandlers{Svc: svc, Store: st, Person: func(*http.Request) Person { return Person{UserID: uid, NoLimit: true} }}

	b.Run("old_full_hydrate_1000", func(b *testing.B) {
		for range b.N {
			vs, err := svc.Views(ctx, "1=1")
			if err != nil {
				b.Fatal(err)
			}
			_ = vs[:min(len(vs), 200)]
		}
	})
	b.Run("new_sql_page_200", func(b *testing.B) {
		req := httptest.NewRequest("GET", "/api/v1/asks?limit=200&offset=0", nil)
		for range b.N {
			rec := httptest.NewRecorder()
			h.listAsks(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status %d", rec.Code)
			}
		}
	})
}
