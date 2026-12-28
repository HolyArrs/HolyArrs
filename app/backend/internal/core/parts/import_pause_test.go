package parts

import (
	"context"
	"database/sql"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// #1884: while an import runs, automatic searches, grabs and list syncs
// wait; they run again when it ends, and a move whose Job died in a crash
// holds nothing.
func TestImportPausesSearchesAndSyncs(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	c := &Control{Store: s, Reg: jobs.NewRegistry()}
	if err := c.Load(ctx); err != nil {
		t.Fatal(err)
	}
	q := jobs.New(s, jobs.Options{})
	jid, _, err := q.Enqueue(ctx, "migrate_move", nil, nil, "", domain.System)
	if err != nil {
		t.Fatal(err)
	}
	fresh := func() { c.imp.at.Store(0) }
	held := func(kind string) bool {
		fresh()
		return c.Held(ctx, s.Read(), kind, nil)
	}
	for _, k := range []string{"search_slot", "search_missing", "feed_check", "sync_plex_watchlists", "sync_outside_lists"} {
		if held(k) {
			t.Fatalf("%s held with no import", k)
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO moves (id, created_at, owner_id, state, job_id) VALUES (1, '2026-12-09T00:00:00Z', 1, 'running', ?)", jid)
	fresh()
	if !c.Active() {
		t.Fatal("the gate is not active while an import runs")
	}
	for _, k := range []string{"search_slot", "search_missing", "search_season", "search_album", "feed_check", "grab_held", "send_group", "sync_plex_watchlists", "sync_outside_lists"} {
		if !held(k) {
			t.Fatalf("%s not held while an import runs", k)
		}
		fresh()
		if !c.KindOff(k) {
			t.Fatalf("%s still scheduled while an import runs", k)
		}
	}
	fresh()
	for _, k := range c.OffKinds() {
		if k == "migrate_move" || k == "scan_title" {
			t.Fatalf("%s held by the import pause", k)
		}
	}
	if held("migrate_move") || held("rescan_title") {
		t.Fatal("the import's own work is held")
	}
	// A crash: the move's Job is gone, so nothing waits on it.
	exec("UPDATE jobs SET state = 'failed' WHERE id = ?", jid)
	if held("search_slot") || held("sync_plex_watchlists") {
		t.Fatal("a dead import still holds searches")
	}
	// Done: searches run again.
	exec("UPDATE jobs SET state = 'running' WHERE id = ?", jid)
	if !held("search_slot") {
		t.Fatal("running again but not held")
	}
	exec("UPDATE moves SET state = 'done' WHERE id = 1")
	if held("search_slot") {
		t.Fatal("still held after the import finished")
	}
}

// An import that hands-off mode keeps in the queue pauses nothing, for it
// would wait as long as the mode is on. One that runs still does, and so does
// an undo, which the mode does not hold.
func TestImportHeldByHandsOffPausesNothing(t *testing.T) {
	cases := []struct {
		name                     string
		move, job, undo, undoJob string
		off, on                  bool // paused with the mode off and on
	}{
		{"cut off by a restart", "running", "queued", "", "", true, false},
		{"not started yet", "queued", "queued", "", "", true, false},
		{"running", "running", "running", "", "", true, true},
		{"undo waits its turn", "done", "done", "queued", "queued", true, true},
		{"undo runs", "done", "done", "running", "running", true, true},
		{"done", "done", "done", "", "", false, false},
		{"its job is gone", "running", "failed", "", "", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := database.Open(t.TempDir(), database.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			ctx := context.Background()
			c := &Control{Store: s, Reg: jobs.NewRegistry()}
			if err := c.Load(ctx); err != nil {
				t.Fatal(err)
			}
			q := jobs.New(s, jobs.Options{})
			job := func(kind, state string) any {
				if state == "" {
					return nil
				}
				id, _, err := q.Enqueue(ctx, kind, nil, nil, "", domain.System)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Write(ctx, func(tx *sql.Tx) error {
					_, err := tx.Exec("UPDATE jobs SET state = ? WHERE id = ?", state, id)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				return id
			}
			move, undo := job("migrate_move", tc.job), job("migrate_undo", tc.undoJob)
			if err := s.Write(ctx, func(tx *sql.Tx) error {
				_, err := tx.Exec("INSERT INTO moves (id, created_at, owner_id, state, job_id, undo_state, undo_job_id) VALUES (1, '2026-12-09T00:00:00Z', 1, ?, ?, ?, ?)",
					tc.move, move, tc.undo, undo)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			// The answer kept from the first look serves the switches after it:
			// turning the mode off must bring the pause back at once.
			for _, on := range []bool{true, false, true, false} {
				if err := SetHandsOff(ctx, s, c, on, domain.System); err != nil {
					t.Fatal(err)
				}
				want := tc.off
				if on {
					want = tc.on
				}
				for _, k := range []string{"search_slot", "search_missing", "feed_check", "grab_held", "sync_outside_lists"} {
					if c.Held(ctx, s.Read(), k, nil) != want || c.KindOff(k) != want {
						t.Fatalf("hands-off %v: %s paused %v, want %v", on, k, !want, want)
					}
				}
				if got := c.Held(ctx, s.Read(), "migrate_move", nil); got != on {
					t.Fatalf("hands-off %v: the import itself is held %v", on, got)
				}
				if got := ImportRunning(ctx, s.Read()); got != want {
					t.Fatalf("hands-off %v: ImportRunning %v, want %v", on, got, want)
				}
				if got := ImportHeld(ctx, s.Read(), 1); got != (on && tc.off && !tc.on) {
					t.Fatalf("hands-off %v: ImportHeld %v", on, got)
				}
			}
		})
	}
}

// The mode goes off, the waiting import starts, and the mode goes on again at
// once: the import runs, so it pauses searches, whatever was read before.
func TestImportStartedBetweenHandsOffSwitchesPauses(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	c := &Control{Store: s, Reg: jobs.NewRegistry()}
	if err := c.Load(ctx); err != nil {
		t.Fatal(err)
	}
	id, _, err := jobs.New(s, jobs.Options{}).Enqueue(ctx, "migrate_move", nil, nil, "", domain.System)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(q, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	mode := func(on, paused bool) {
		t.Helper()
		if err := SetHandsOff(ctx, s, c, on, domain.System); err != nil {
			t.Fatal(err)
		}
		if got := c.Held(ctx, s.Read(), "search_slot", nil); got != paused {
			t.Fatalf("mode on %v: search paused %v, want %v", on, got, paused)
		}
	}
	exec("INSERT INTO moves (id, created_at, owner_id, state, job_id) VALUES (1, '2026-12-09T00:00:00Z', 1, 'running', ?)", id)
	mode(true, false)
	mode(false, true)
	exec("UPDATE jobs SET state = 'running' WHERE id = ?", id)
	mode(true, true)
}
