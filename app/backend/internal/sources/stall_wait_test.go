package sources

import (
	"context"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A Release whose Downloads keep stalling (a dead VPN) is held for a wait
// that grows with each stall in a row: 1 day, then 2, 4, at most 7. It is
// never turned down for it.
func TestStalledReleaseWaitsLongerEachTime(t *testing.T) {
	old := time.Now().Add(-2 * time.Hour)
	lf := &liveFeed{}
	lf.set(feedOf(item(web1080, old, 50, "")))
	f := seed(t, lf.url(t))
	slot := &domain.Subject{Type: "slot", ID: f.slotID}
	if j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, slot, map[string]any{"choose": false}); j.State != "done" {
		t.Fatalf("first search %s", j.State)
	}
	rel := relByName(t, f, web1080)
	// stalled sets the streak the way a failed Download writes it.
	stalled := func(n int, ago time.Duration) {
		exec(t, f, "DELETE FROM release_stalls")
		if n > 0 {
			exec(t, f, "INSERT INTO release_stalls (name, count, last_at) VALUES (?, ?, ?)", web1080, n, database.FormatTime(time.Now().Add(-ago)))
		}
	}
	search := func() (mediafiles.Slot, domain.Release) {
		t.Helper()
		exec(t, f, "UPDATE slots SET state = 'wanted', chosen_release_id = NULL, held_release_id = NULL WHERE id = ?", f.slotID)
		exec(t, f, "UPDATE releases SET state = 'judged', hold_until = NULL WHERE id = ?", rel.ID)
		if j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, slot, nil); j.State != "done" {
			t.Fatalf("search %s", j.State)
		}
		return slotState(t, f), relByName(t, f, web1080)
	}
	near := func(got *time.Time, want time.Duration) bool {
		return got != nil && got.Sub(time.Now().Add(want)).Abs() < 5*time.Minute
	}

	stalled(1, time.Hour)
	if sl, r := search(); sl.State != mediafiles.SlotHeld || r.State != "held" || !near(r.HoldUntil, 23*time.Hour) {
		t.Fatalf("one stall: slot %s, release %s until %v", sl.State, r.State, r.HoldUntil)
	}
	stalled(2, 0)
	if _, r := search(); r.State != "held" || !near(r.HoldUntil, 48*time.Hour) {
		t.Fatalf("two stalls: release %s until %v", r.State, r.HoldUntil)
	}
	stalled(5, 0)
	if _, r := search(); r.State != "held" || !near(r.HoldUntil, 7*24*time.Hour) {
		t.Fatalf("five stalls: release %s until %v (cap 7 days)", r.State, r.HoldUntil)
	}
	// The wait is over: sent again.
	stalled(1, 25*time.Hour)
	if sl, _ := search(); sl.State != mediafiles.SlotChosen {
		t.Fatalf("wait over: slot %s", sl.State)
	}
}

// Clearing a Held Release (by id or all) also clears its stall record so the
// next automatic search chooses it instead of holding it again.
func TestRemoveHeldClearsStallRecord(t *testing.T) {
	for _, tc := range []struct {
		name string
		all  bool
	}{
		{"single", false},
		{"all", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := time.Now().Add(-2 * time.Hour)
			lf := &liveFeed{}
			lf.set(feedOf(item(web1080, old, 50, "")))
			f := seed(t, lf.url(t))
			sr := &Searcher{Store: f.s}
			slot := &domain.Subject{Type: "slot", ID: f.slotID}

			exec(t, f, "INSERT INTO release_stalls (name, count, last_at) VALUES (?, ?, ?)", web1080, 2, database.FormatTime(time.Now()))
			if j := runKind(t, f, sr, jobs.KindSearchSlot, slot, nil); j.State != "done" {
				t.Fatalf("first search %s", j.State)
			}
			rel := relByName(t, f, web1080)
			if rel.State != "held" {
				t.Fatalf("want held before clear, got %s", rel.State)
			}

			clearID := rel.ID
			if tc.all {
				clearID = 0
			}
			if n, err := sr.RemoveHeld(context.Background(), clearID, domain.System); err != nil || n != 1 {
				t.Fatalf("RemoveHeld(%d) = %d, %v; want 1, nil", clearID, n, err)
			}
			stalls, err := mediafiles.StallStreaks(context.Background(), f.s.Read(), []string{web1080})
			if err != nil {
				t.Fatal(err)
			}
			if len(stalls) != 0 {
				t.Fatalf("release_stalls not cleared after RemoveHeld: %+v", stalls)
			}

			// The next automatic search should choose the release, not hold it again.
			if j := runKind(t, f, sr, jobs.KindSearchSlot, slot, nil); j.State != "done" {
				t.Fatalf("second search %s", j.State)
			}
			if sl := slotState(t, f); sl.State != mediafiles.SlotChosen {
				t.Fatalf("after clearing Held, next search got slot state %s; want chosen", sl.State)
			}
		})
	}
}

// After a Download stalls, the next Release (a different name, no streak of
// its own) is not sent into the same dead route: it is held with the stalled
// one. Once the route is alive again, it is chosen.
func TestNextReleaseWaitsAfterAStall(t *testing.T) {
	old := time.Now().Add(-2 * time.Hour)
	lf := &liveFeed{}
	lf.set(feedOf(item(web1080, old, 50, "")))
	f := seed(t, lf.url(t))
	slot := &domain.Subject{Type: "slot", ID: f.slotID}
	if j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, slot, map[string]any{"choose": false}); j.State != "done" {
		t.Fatalf("first search %s", j.State)
	}
	rel := relByName(t, f, web1080)
	var proto string
	if err := f.s.Read().QueryRow("SELECT protocol FROM releases WHERE id = ?", rel.ID).Scan(&proto); err != nil {
		t.Fatal(err)
	}
	dead := map[string]time.Time{}
	sr := &Searcher{Store: f.s, DeadRoutes: func(context.Context, time.Time) (map[string]time.Time, error) { return dead, nil }}
	search := func(params map[string]any) (mediafiles.Slot, domain.Release) {
		t.Helper()
		exec(t, f, "UPDATE slots SET state = 'wanted', chosen_release_id = NULL, held_release_id = NULL WHERE id = ?", f.slotID)
		exec(t, f, "UPDATE releases SET state = 'judged', hold_until = NULL WHERE id = ?", rel.ID)
		if j := runKind(t, f, sr, jobs.KindSearchSlot, slot, params); j.State != "done" {
			t.Fatalf("search %s", j.State)
		}
		return slotState(t, f), relByName(t, f, web1080)
	}
	dead[proto] = time.Now().Add(23 * time.Hour)
	if sl, r := search(nil); sl.State != mediafiles.SlotHeld || r.State != "held" || r.HoldUntil == nil || r.HoldUntil.Sub(dead[proto]).Abs() > time.Minute {
		t.Fatalf("after a stall: slot %s, release %s until %v", sl.State, r.State, r.HoldUntil)
	}
	// A person's own search is never held.
	if _, r := search(map[string]any{"by_hand": true}); r.State == "held" {
		t.Fatalf("a hand search was held")
	}
	// Another protocol is not affected.
	dead[proto+"x"], dead[proto] = dead[proto], time.Time{}
	delete(dead, proto)
	if sl, _ := search(nil); sl.State != mediafiles.SlotChosen {
		t.Fatalf("route alive: slot %s", sl.State)
	}
}
