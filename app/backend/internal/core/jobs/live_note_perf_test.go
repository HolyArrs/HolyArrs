package jobs

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func TestLiveNoteAndQueuedSlotSearchesUseJobsNextIndex(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	assertPlan := func(name, query string, args ...any) {
		t.Helper()
		rows, err := st.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatalf("%s explain: %v", name, err)
		}
		var lines []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatalf("%s scan: %v", name, err)
			}
			lines = append(lines, detail)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("%s rows err: %v", name, err)
		}
		joined := strings.Join(lines, "\n")
		if !strings.Contains(joined, "SEARCH jobs USING INDEX jobs_next") {
			t.Fatalf("%s expected jobs_next index, got:\n%s", name, joined)
		}
		if strings.Contains(joined, "jobs_subject") {
			t.Fatalf("%s unexpectedly used jobs_subject:\n%s", name, joined)
		}
	}

	assertPlan("liveNoteSQL", liveNoteSQL, "site_wait", "grab", "release_id", int64(1), "site_wait")
	assertPlan("liveNotesSQL", liveNotesSQL, "release_id", "site_wait", "grab", "site_wait")
	assertPlan("queuedSlotSearchesWhere", "SELECT id FROM jobs WHERE "+queuedSlotSearchesWhere, KindSearchSlot)

	if err := st.Write(ctx, func(tx *sql.Tx) error {
		const ins = `INSERT INTO jobs (created_at, created_by, updated_at, updated_by, kind, params, priority, state, run_after, result, error, asked_by)
			VALUES ('2026-01-01T00:00:00Z', '{"kind":"system"}', '2026-01-01T00:00:00Z', '{"kind":"system"}', ?, ?, 'normal', ?, '2099-01-01T00:00:00Z', ?, ?, '{"kind":"system"}')`
		if _, err := tx.Exec(ins, "grab", `{"release_id":10}`, "queued", `{"site_wait":"waiting"}`, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ins, "grab", `{"release_id":11}`, "done", `{"site_wait":"stale"}`, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ins, "grab", `{"release_id":12}`, "running", `{"site_wait":"errored"}`, `{"message":"failed"}`); err != nil {
			return err
		}
		_, err := tx.Exec(ins, KindSearchSlot, `{}`, "queued", `{}`, nil)
		return err
	}); err != nil {
		t.Fatalf("seed jobs: %v", err)
	}

	if got := LiveNote(ctx, st.Read(), "grab", "release_id", 10, "site_wait"); got != "waiting" {
		t.Fatalf("LiveNote(10) = %q, want %q", got, "waiting")
	}
	if got := LiveNote(ctx, st.Read(), "grab", "release_id", 11, "site_wait"); got != "" {
		t.Fatalf("LiveNote(11 done) = %q, want empty", got)
	}
	if got := LiveNote(ctx, st.Read(), "grab", "release_id", 12, "site_wait"); got != "" {
		t.Fatalf("LiveNote(12 errored) = %q, want empty", got)
	}
	notes := LiveNotes(ctx, st.Read(), "grab", "release_id", "site_wait")
	if len(notes) != 1 || notes[10] != "waiting" {
		t.Fatalf("LiveNotes = %v, want map[10:waiting]", notes)
	}
	queued, err := QueuedSlotSearches(ctx, st.Read())
	if err != nil || len(queued) != 1 {
		t.Fatalf("QueuedSlotSearches = (%d, %v), want (1, nil)", len(queued), err)
	}
}
