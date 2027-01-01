package sources

import (
	"bytes"
	"context"
	"log"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A list that stops being readable halfway through a feed check does not cost a
// title's second copy the Release the first one took (#3601, #3609).
func TestFeedCheckKeepsGoingWhenAListFailsHalfway(t *testing.T) {
	const episode, album = "Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL", "Velvet Cartography - Low Tide Atlas (2019) [FLAC]"
	seeds := map[string]func(*testing.T) fixture{
		"movie": func(t *testing.T) fixture {
			lf := &liveFeed{}
			lf.set(feedOf(item(web1080, time.Now().Add(-2*time.Hour), 50, "")))
			f := seed(t, lf.url(t))
			secondCopy(t, f)
			return f
		},
		"show": func(t *testing.T) fixture {
			ts := &tvServer{answer: func(url.Values) []string { return []string{episode} }}
			f := seedShow(t, ts.start(t), nil)
			copySlots(t, f.fixture, f.slots["S01E02"])
			return f.fixture
		},
		"album": func(t *testing.T) fixture {
			ms := &musicServer{answer: func(url.Values) []string { return []string{album} }}
			f := seedArtist(t, ms.start(t))
			f.addCopy(t)
			return f.fixture
		},
	}
	breaks := map[string]func(*testing.T, fixture){
		"dangerous": func(t *testing.T, f fixture) {
			exec(t, f, "ALTER TABLE downloads RENAME COLUMN external_id TO external_id_gone")
		},
		"turned down": func(t *testing.T, f fixture) {
			id := addRelease(t, f, "Some.Other.Release-GRP", "turned_down")
			exec(t, f, "UPDATE releases SET matched_slot_ids = 'x' WHERE id = ?", id)
		},
	}
	for name, seeded := range seeds {
		for list, breakIt := range breaks {
			t.Run(name+" "+list, func(t *testing.T) {
				f := seeded(t)
				feedOn(t, f)
				sent, broken := 0, false
				sr := &Searcher{Store: f.s, OnChosen: func(context.Context, int64, int64) { sent++ }}
				beforeSettle = func(int64) {
					if !broken {
						broken = true
						breakIt(t, f)
					}
				}
				t.Cleanup(func() { beforeSettle = nil })
				j := runKind(t, f, sr, jobs.KindFeedCheck, nil, nil)
				if j.State != "done" || sent != 2 {
					t.Fatalf("job %s %v, %d copies sent", j.State, j.Error, sent)
				}
			})
		}
	}
}

// A waiting season pack writes one line a run, not one per episode, and a pick
// of it by hand fails while the list can't be read (#3609).
func TestHeldPackUnreadLogsOnceAndRefusesByHand(t *testing.T) {
	const pack = "Copper.Valley.S01.1080p.WEB-DL.H.264-QUILL"
	f := seedShow(t, "http://127.0.0.1:1/api", nil)
	held := addRelease(t, f.fixture, pack, "held")
	ids := []int64{f.slots["S01E01"], f.slots["S01E02"], f.slots["S01E03"]}
	exec(t, f.fixture, `UPDATE releases SET verdict = json('{"outcome":"held","reasons":[]}'), matched_slot_ids = ? WHERE id = ?`, jsonText(ids), held)
	for _, id := range ids {
		exec(t, f.fixture, `UPDATE slots SET state = 'held', held_release_id = ?, next_try_at = ? WHERE id = ?`, held, database.FormatTime(time.Now().Add(-time.Minute)), id)
	}
	exec(t, f.fixture, "ALTER TABLE downloads RENAME COLUMN external_id TO external_id_gone")
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(old) })
	sent := 0
	sr := &Searcher{Store: f.s, OnChosen: func(context.Context, int64, int64) { sent++ }}
	runKind(t, f.fixture, sr, jobs.KindGrabHeld, nil, nil)
	if n := strings.Count(out.String(), "keeps waiting"); n != 1 || sent != 0 {
		t.Fatalf("%d lines, %d sent: %s", n, sent, out.String())
	}
	for _, force := range []bool{false, true} {
		if _, err := sr.Choose(t.Context(), held, ids[0], force, domain.System); err == nil || sent != 0 {
			t.Fatalf("picked by hand, force %v: %v, sent %d", force, err, sent)
		}
	}
}
