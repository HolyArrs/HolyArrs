package health

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func explainDetails(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN %q: %v", query, err)
	}
	defer rows.Close()
	var details []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return details
}

func TestSchedulesBatchQueryPlans(t *testing.T) {
	t.Parallel()
	f := newCtl(t)
	db := f.s.Read()

	for _, tc := range []struct {
		name string
		sql  string
	}{
		{"liveCounts", scheduleLiveCountsSQL},
		{"latestFinished", "SELECT * FROM jobs WHERE " + scheduleLatestFinishedWhere},
	} {
		details := explainDetails(t, db, tc.sql)
		joined := strings.Join(details, " | ")
		if !strings.Contains(joined, "jobs_next") {
			t.Errorf("%s: expected jobs_next index in plan, got: %s", tc.name, joined)
		}
		if strings.Contains(joined, "SCAN jobs") {
			t.Errorf("%s: unexpected full table scan on jobs: %s", tc.name, joined)
		}
	}
}

func TestListSchedulesMatchesScheduleView(t *testing.T) {
	t.Parallel()
	f := newCtl(t)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)
	earlier := now.Add(-10 * time.Minute)
	laterStart := now.Add(-2 * time.Minute)
	laterEnd := now.Add(-90 * time.Second)

	err := f.s.Write(ctx, func(tx *sql.Tx) error {
		rows := []struct {
			kind    string
			state   string
			started *time.Time
			ended   *time.Time
			result  string
			errJSON *string
		}{
			// Older done job + newer failed job for feed_check (latest should win)
			{"feed_check", "done", &earlier, &earlier, `{"skipped":"older"}`, nil},
			{"feed_check", "failed", &laterStart, &laterEnd, `{}`, ptr(`{"message":"boom"}`)},
			// Both queued and running jobs for health_check (running should win)
			{"health_check", "queued", nil, nil, `{}`, nil},
			{"health_check", "running", &laterStart, nil, `{}`, nil},
			// Queued only + cancelled finished with skipped note for search_missing
			{"search_missing", "cancelled", &laterStart, &laterEnd, `{"skipped":"all caught up"}`, nil},
			{"search_missing", "queued", nil, nil, `{}`, nil},
		}
		for _, r := range rows {
			var sAt, eAt any
			if r.started != nil {
				sAt = database.FormatTime(*r.started)
			}
			if r.ended != nil {
				eAt = database.FormatTime(*r.ended)
			}
			var errCol any
			if r.errJSON != nil {
				errCol = *r.errJSON
			}
			if _, err := tx.Exec(
				`INSERT INTO jobs (created_at, created_by, updated_at, updated_by, kind, params, priority, state, attempt, max_attempts, run_after, started_at, ended_at, result, error, asked_by)
				 VALUES (?, '{"kind":"system"}', ?, '{"kind":"system"}', ?, '{}', 'normal', ?, 1, 3, ?, ?, ?, ?, ?, '{"kind":"system"}')`,
				database.FormatTime(now), database.FormatTime(now), r.kind, r.state, database.FormatTime(now), sAt, eAt, r.result, errCol,
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var got schedulesAnswer
	if err := json.Unmarshal(do(t, "GET", f.srv.URL+"/api/v1/schedules", "", 200), &got); err != nil {
		t.Fatal(err)
	}

	// Verify specific batched behaviors.
	feed := scheduleNamed(t, got, "feed_check")
	if feed.LastJob != "failed" || feed.LastJobError != "boom" || feed.LastJobSeconds == nil || *feed.LastJobSeconds != 30 {
		t.Fatalf("feed_check unexpected: %+v", feed)
	}
	health := scheduleNamed(t, got, "health_check")
	if health.State != "running" {
		t.Fatalf("health_check expected running, got %+v", health)
	}
	missing := scheduleNamed(t, got, "search_missing")
	if missing.State != "queued" || missing.LastJob != "cancelled" || missing.LastJobNote != "all caught up" {
		t.Fatalf("search_missing unexpected: %+v", missing)
	}

	// Full parity against single-schedule scheduleView for every schedule row.
	scs, err := database.Select[domain.Schedule](ctx, f.s.Read(), "schedules", "1=1 ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Schedules) != len(scs) {
		t.Fatalf("schedule count mismatch: got %d want %d", len(got.Schedules), len(scs))
	}
	for i, sc := range scs {
		want, err := f.sch.scheduleView(ctx, f.s.Read(), sc)
		if err != nil {
			t.Fatal(err)
		}
		// Compare JSON-normalized representations so time formatting matches HTTP output.
		wantJSON, _ := json.Marshal(want)
		gotJSON, _ := json.Marshal(got.Schedules[i])
		var wantMap, gotMap map[string]any
		_ = json.Unmarshal(wantJSON, &wantMap)
		_ = json.Unmarshal(gotJSON, &gotMap)
		if !reflect.DeepEqual(gotMap, wantMap) {
			t.Errorf("schedule %s mismatch:\n got: %s\nwant: %s", sc.Kind, gotJSON, wantJSON)
		}
	}
}

func ptr(s string) *string { return &s }
