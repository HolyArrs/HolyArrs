package sources

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// fullSource gives the Source a limit of one pick an hour and uses it, ago.
func fullSource(t *testing.T, f fixture, ago time.Duration) {
	t.Helper()
	exec(t, f, `UPDATE sources SET limits = '{"grabs_per_window":1,"window_seconds":3600}' WHERE id = ?`, f.srcID)
	var relID int64
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		r := &domain.Release{SourceID: f.srcID, Name: "Other", LinkRef: "x", Protocol: "torrent", Flags: []string{}, Parsed: map[string]any{},
			MatchedSlotIDs: []int64{}, Verdict: map[string]any{}, FoundBy: "auto_search", State: "chosen"}
		_, err := database.Insert(tx, "releases", r, domain.System)
		relID = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	exec(t, f, "UPDATE releases SET updated_at = ? WHERE id = ?", database.FormatTime(time.Now().Add(-ago)), relID)
}

// wantHeldForLimit checks the Slot waits for web1080 until the used pick is an hour old, and says the limit is why.
func wantHeldForLimit(t *testing.T, f fixture, name string, ago time.Duration) {
	t.Helper()
	sl, rel := slotState(t, f), relByName(t, f, name)
	if sl.State != mediafiles.SlotHeld || rel.State != "held" || rel.HoldUntil == nil {
		t.Fatalf("slot %s, release %s until %v; want both held", sl.State, rel.State, rel.HoldUntil)
	}
	if want := time.Now().Add(time.Hour - ago); rel.HoldUntil.Sub(want).Abs() > time.Minute {
		t.Fatalf("held until %v, want about %v", rel.HoldUntil, want)
	}
	if sl.LastReason == nil || !strings.Contains(*sl.LastReason, "(its limit)") {
		t.Fatalf("slot reason %v does not name the limit", sl.LastReason)
	}
}

func TestPickLimit_SearchHoldsAndSaysWhy(t *testing.T) {
	lf := &liveFeed{}
	lf.set(feedOf(item(web1080, time.Now().Add(-time.Hour), 10, "")))
	f := seed(t, lf.url(t))
	fullSource(t, f, 30*time.Minute)
	runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, nil)
	wantHeldForLimit(t, f, web1080, 30*time.Minute)

	// The used pick leaves the window: the wait ends and the Release is sent.
	exec(t, f, "UPDATE releases SET updated_at = ? WHERE name = 'Other'", database.FormatTime(time.Now().Add(-2*time.Hour)))
	exec(t, f, "UPDATE slots SET next_try_at = ?", database.FormatTime(time.Now().Add(-time.Second)))
	sent := 0
	runKind(t, f, &Searcher{Store: f.s, OnChosen: func(context.Context, int64, int64) { sent++ }}, jobs.KindGrabHeld, nil, nil)
	if slotState(t, f).State != mediafiles.SlotChosen || sent != 1 {
		t.Fatalf("slot %s, sent %d", slotState(t, f).State, sent)
	}
}

func TestPickLimit_FeedHoldsInsteadOfPassingOver(t *testing.T) {
	lf := &liveFeed{}
	lf.set(feedOf(item(tv720, time.Now(), 50, "")))
	f := seed(t, lf.url(t))
	feedOn(t, f)
	fullSource(t, f, 10*time.Minute)
	runKind(t, f, &Searcher{Store: f.s}, jobs.KindFeedCheck, nil, nil)
	wantHeldForLimit(t, f, tv720, 10*time.Minute)
}

// A delay that ends while the Source is full sends nothing and waits on.
func TestPickLimit_DelayedReleaseWaitsForRoom(t *testing.T) {
	f, rel := holdForFeed(t)
	fullSource(t, f, 20*time.Minute)
	sent := 0
	sr := &Searcher{Store: f.s, OnChosen: func(context.Context, int64, int64) { sent++ }}
	runKind(t, f, sr, jobs.KindGrabHeld, nil, nil)
	if sent != 0 {
		t.Fatalf("sent %d over the limit", sent)
	}
	wantHeldForLimit(t, f, rel.Name, 20*time.Minute)
	if due, _, err := sr.ProbeGrabHeld(context.Background(), time.Now()); err != nil || due {
		t.Fatalf("still due %v %v, so the job would run every minute", due, err)
	}
}

// Two picks settling at once can't both take the last one.
func TestPickLimit_TwoSettlesAtOnce(t *testing.T) {
	f := seedShow(t, "http://unused/api", nil)
	exec(t, f.fixture, `UPDATE sources SET limits = '{"grabs_per_window":1,"window_seconds":3600}'`)
	for i := range 5 {
		exec(t, f.fixture, "UPDATE releases SET state = 'passed_over' WHERE state = 'chosen'")
		exec(t, f.fixture, "UPDATE slots SET state = 'wanted'")
		ids := []int64{}
		if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
			for range 2 {
				r := &domain.Release{SourceID: f.srcID, Name: "R", LinkRef: "x", Protocol: "torrent", Flags: []string{}, Parsed: map[string]any{},
					MatchedSlotIDs: []int64{}, Verdict: map[string]any{}, FoundBy: "auto_search", State: "judged"}
				if _, err := database.Insert(tx, "releases", r, domain.System); err != nil {
					return err
				}
				ids = append(ids, r.ID)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		sr := &Searcher{Store: f.s}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for k, slot := range []int64{f.slots["S01E01"], f.slots["S01E02"]} {
			wg.Go(func() { errs[k] = sr.settleChosen(context.Background(), slot, ids[k], "R", domain.System) })
		}
		wg.Wait()
		ok, full := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case sourceFull(err) != nil:
				full++
			}
		}
		if ok != 1 || full != 1 {
			t.Fatalf("try %d: %v", i, errs)
		}
	}
}

// A person's pick over the limit asks first, naming it.
func TestPickLimit_HandPickNeedsForce(t *testing.T) {
	lf := &liveFeed{}
	lf.set(feedOf(item(web1080, time.Now().Add(-time.Hour), 10, "")))
	f := seed(t, lf.url(t))
	fullSource(t, f, time.Minute)
	runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, map[string]any{"choose": false})
	rel := relByName(t, f, web1080)
	sr := &Searcher{Store: f.s}
	_, err := sr.Choose(context.Background(), rel.ID, f.slotID, false, domain.System)
	if err == nil || !strings.Contains(err.Error(), "(its limit)") || slotState(t, f).State == mediafiles.SlotChosen {
		t.Fatalf("over the limit without asking: %v", err)
	}
	if _, err := sr.Choose(context.Background(), rel.ID, f.slotID, true, domain.System); err != nil {
		t.Fatal(err)
	}
}

// Episodes past the limit that no other Release fills are held, not dropped.
func TestPickLimit_ShowPicksWaitForRoom(t *testing.T) {
	f := seed(t, (&liveFeed{}).url(t))
	src := domain.Source{Meta: domain.Meta{ID: f.srcID}, Name: "s", Limits: domain.SourceLimits{GrabsPerWindow: 1}}
	vs := []mediafiles.Verdict{{Passed: true, Rank: 1, SlotIDs: []int64{1}}, {Passed: true, Rank: 2, SlotIDs: []int64{2}}}
	picks := (&Searcher{Store: f.s}).pickShow(context.Background(), []found{{src: src}, {src: src}}, vs, time.Now())
	if len(picks) != 2 || picks[0].held || !picks[1].held || vs[1].HoldUntil == nil || limitWhy(vs[1]) == "" {
		t.Fatalf("picks %+v, second %q until %v", picks, vs[1].Outcome, vs[1].HoldUntil)
	}
}

// A send that failed gives its pick back; sending it again must find room.
func TestPickLimit_ResendWaitsForRoom(t *testing.T) {
	lf := &liveFeed{}
	lf.set(feedOf(item(br1080, time.Now().Add(-time.Hour), 10, "")))
	f := seed(t, lf.url(t))
	sent := 0
	sr := &Searcher{Store: f.s}
	runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, nil)
	rel := relByName(t, f, br1080)
	sr.OnChosen = func(context.Context, int64, int64) { sent++ }
	exec(t, f, "UPDATE slots SET state = 'wanted', chosen_release_id = NULL, last_reason = 'not sent: the Downloader did not answer'")
	exec(t, f, "UPDATE releases SET state = 'passed_over' WHERE id = ?", rel.ID)
	fullSource(t, f, time.Minute)
	if err := sr.Resend(context.Background(), f.slotID, rel.ID, domain.System); err != nil || sent != 0 {
		t.Fatalf("sent %d over the limit: %v", sent, err)
	}
	wantHeldForLimit(t, f, br1080, time.Minute)
}

// Another Slot taking a Release that is chosen already adds no pick, and never turns it into a held one.
func TestPickLimit_ChosenReleaseStaysChosen(t *testing.T) {
	lf := &liveFeed{}
	lf.set(feedOf(item(web1080, time.Now().Add(-time.Hour), 10, "")))
	f := seed(t, lf.url(t))
	exec(t, f, `UPDATE sources SET limits = '{"grabs_per_window":1,"window_seconds":3600}'`)
	for range 2 {
		exec(t, f, "UPDATE slots SET state = 'wanted', chosen_release_id = NULL")
		runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, nil)
		r := relByName(t, f, web1080)
		t.Log(r.ID, r.State, r.Verdict["reasons"], *slotState(t, f).LastReason)
	}
	if got := relByName(t, f, web1080); got.State != "chosen" || slotState(t, f).State != mediafiles.SlotChosen {
		t.Fatalf("release %s, slot %s", got.State, slotState(t, f).State)
	}
}

// A queued followed group Release is not sent once the group's auto download is off.
func TestPickLimit_GroupQueueFollowsTheGroup(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/api")
	fullSource(t, f, time.Minute)
	var id int64
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO followed_groups (id, name, auto_download, created_at) VALUES (1, 'QUILL', 1, ?)", database.FormatTime(time.Now())); err != nil {
			return err
		}
		res, err := tx.Exec("INSERT INTO group_releases (group_id, source_id, name, link_ref, protocol, seen_at) VALUES (1, ?, 'x', 'magnet:?xt=urn:btih:a', 'torrent', ?)",
			f.srcID, database.FormatTime(time.Now()))
		if err == nil {
			id, _ = res.LastInsertId()
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sent := 0
	sr := &Searcher{Store: f.s, SendOutside: func(context.Context, int64, string, string, string, string, domain.Source) (string, error) {
		sent++
		return "q", nil
	}}
	sr.sendGroupAuto(context.Background(), []int64{id})
	if sent != 0 || len(sr.groups.waiting) != 1 {
		t.Fatalf("sent %d, waiting %v", sent, sr.groups.waiting)
	}
	exec(t, f, "UPDATE followed_groups SET auto_download = 0")
	exec(t, f, "UPDATE releases SET updated_at = ?", database.FormatTime(time.Now().Add(-2*time.Hour)))
	sr.sendGroupAuto(context.Background(), nil)
	if sent != 0 || len(sr.groups.waiting) != 0 {
		t.Fatalf("after auto off: sent %d, waiting %v", sent, sr.groups.waiting)
	}
	exec(t, f, "UPDATE followed_groups SET auto_download = 1")
	sr.sendGroupAuto(context.Background(), []int64{id})
	if sent != 1 {
		t.Fatalf("with room: sent %d", sent)
	}
}
