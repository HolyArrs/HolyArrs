package sources

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// An episode nothing usable is found for is asked once more: by words without
// season and ep, then by its running number in aired order.
func TestLastTry(t *testing.T) {
	// byWords answers only a plain search whose words are text.
	byWords := func(text string, names ...string) func(url.Values) []string {
		return func(q url.Values) []string {
			if q.Get("t") == "search" && q.Get("q") == text && !q.Has("season") && !q.Has("ep") {
				return names
			}
			return nil
		}
	}
	for _, c := range []struct {
		name, order string
		hand, file  bool
		answer      func(url.Values) []string
		asks        int
		chosen      string
	}{
		{"filed under another number", "aired", false, false, byWords("Copper Valley S01E02", "Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"), 3,
			"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"},
		{"running number in aired order", "aired", false, false, byWords("Copper Valley 02", "[Dodgy] Copper Valley - 02 (1080p)"), 4,
			"[Dodgy] Copper Valley - 02 (1080p)"},
		{"another show and episode are refused", "aired", false, false,
			byWords("Copper Valley S01E02", "Copper.Valley.Rising.S01E02.1080p.WEB-DL.H.264-QUILL", "Copper.Valley.S01E03.1080p.WEB-DL.H.264-QUILL"), 4, ""},
		{"nothing anywhere", "aired", false, false, byWords("x"), 4, ""},
		{"absolute order asked its number already", "absolute", false, false, byWords("x"), 4, ""},
		{"found by the normal search", "aired", false, false, func(url.Values) []string {
			return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"}
		}, 1, "Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"},
		{"a copy in place is not searched further", "aired", false, true, byWords("x"), 2, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts := &tvServer{answer: c.answer}
			f := seedShow(t, ts.start(t), func(label string, sl *mediafiles.Slot) {
				if c.file && label == "S01E02" {
					sl.State = mediafiles.SlotBetterWanted
				}
			})
			setOrder(t, f, c.order)
			if c.file {
				addFile(t, f, f.slots["S01E02"], "Copper.Valley.S01E02.720p.HDTV.x264-OXBOW")
			}
			var params map[string]any
			if c.hand {
				params = map[string]any{"by_hand": true}
			}
			j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, params)
			if j.State != "done" {
				t.Fatalf("job %s %+v", j.State, j.Error)
			}
			if len(ts.queries) != c.asks {
				t.Fatalf("want %d asks, got %d: %v", c.asks, len(ts.queries), ts.queries)
			}
			st := f.state(t, "S01E02")
			if c.chosen == "" {
				if st == mediafiles.SlotChosen {
					t.Fatalf("something was taken: %v", j.Result)
				}
				return
			}
			if r := relByName(t, f.fixture, c.chosen); st != mediafiles.SlotChosen || !strings.EqualFold(r.State, "chosen") {
				t.Fatalf("S01E02 %s (%s %v)", st, r.State, reasonCodes(r))
			}
		})
	}
}

// A person's list asks the last try too when nothing in it passes.
func TestLastTry_ChooseList(t *testing.T) {
	ts := &tvServer{answer: func(q url.Values) []string {
		if q.Get("q") == "Copper Valley S01E02" {
			return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"}
		}
		return nil
	}}
	f := seedShow(t, ts.start(t), nil)
	runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]},
		map[string]any{"by_hand": true, "choose": false})
	relByName(t, f.fixture, "Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL")
}

// The running number is asked under the show's own name, not a short other
// name, and not when another Library show carries that name.
func TestLastTry_RunningName(t *testing.T) {
	ti := mediafiles.Title{Kind: "show", Name: "Copper Valley", Aliases: []string{"CVLY"}}
	ep := &epSlot{ref: mediafiles.EpisodeRef{Season: 1, Episode: 2, Absolute: 2}}
	for _, shared := range []bool{false, true} {
		q := Query{Title: ti.Name, TV: true}
		q.other.shared = func(context.Context, string) (bool, bool) { return shared, false }
		got := lastTryQueries(context.Background(), ti, q, ep)
		if shared && len(got) != 1 || !shared && (len(got) != 2 || got[1].Title != "Copper Valley 02") {
			t.Fatalf("shared %v: %+v", shared, got)
		}
	}
}

// A built-in site near its limit is not asked by the last try.
func TestLastTry_SiteAtItsLimit(t *testing.T) {
	c := New(Config{Format: "site", PerWindow: 10, Window: time.Hour})
	for range 3 {
		c.hits = append(c.hits, time.Now())
	}
	items, _, err := c.search(context.Background(), Query{TV: true, Title: "Copper Valley 02", byName: true, running: 2})
	if items != nil || err != nil {
		t.Fatalf("asked anyway: %v %v", items, err)
	}
}

// A Library show named with its year carries the name without it too.
func TestLastTry_NameWithAYearIsShared(t *testing.T) {
	l := newSharedNames([]mediafiles.ShowName{{ID: 2, Name: "Copper Valley (2023)", Year: 2023}})
	year := 1996
	if shared, _ := l.has("Copper Valley", 1, &year); !shared {
		t.Fatal("not shared")
	}
}
