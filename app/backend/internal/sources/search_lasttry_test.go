package sources

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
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

// The last try is made on the first search and then once a week, whatever the
// day, and never skipped for longer when the searches lie further apart.
func TestLastTry_OnceAWeek(t *testing.T) {
	start := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for id := int64(1); id <= 9; id++ {
		var last *time.Time
		n := 0
		for d := range 29 {
			now := start.AddDate(0, 0, d)
			if lastTryDue(last, id, now) {
				n++
			}
			last = &now
		}
		if n != 5 && n != 6 { // the first, then one a week
			t.Errorf("item %d: %d tries in four weeks", id, n)
		}
		if far := start.AddDate(0, 0, 7); !lastTryDue(&start, id, far) {
			t.Errorf("item %d: not due after a week", id)
		}
	}
}

// Which searches make the last try: an automatic one of an episode searched
// a moment ago does not, a person's, a season search's and one after a failed
// download do.
func TestLastTry_WhoAsks(t *testing.T) {
	for _, c := range []struct {
		name   string
		state  mediafiles.SlotState
		params map[string]any
		asks   int
	}{
		{"automatic", mediafiles.SlotWanted, nil, 2},
		{"a person", mediafiles.SlotWanted, map[string]any{"by_hand": true}, 4},
		{"after a season search", mediafiles.SlotWanted, map[string]any{lastTryParam: true}, 4},
		{"after a failed download", mediafiles.SlotFailed, nil, 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts := &tvServer{answer: func(url.Values) []string { return nil }}
			f := seedShow(t, ts.start(t), func(label string, sl *mediafiles.Slot) {
				if label == "S01E02" {
					sl.State = c.state
				}
			})
			setOrder(t, f, "aired") // gives the episodes running numbers
			s := &Searcher{Store: f.s}
			s.touchSearched(context.Background(), f.items["S01E02"])
			runKind(t, f.fixture, s, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, c.params)
			if len(ts.queries) != c.asks {
				t.Fatalf("want %d asks, got %d: %v", c.asks, len(ts.queries), ts.queries)
			}
		})
	}
}

// With automatic downloads off, a release that passed ends the search: more
// requests could not make anything be taken.
func TestLastTry_DownloadsOff(t *testing.T) {
	ts := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"} }}
	f := seedShow(t, ts.start(t), nil)
	setSetting(t, f.fixture, SettingAutoDownloads, "false")
	runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	for _, q := range ts.queries {
		if q.Get("t") == "search" {
			t.Fatalf("the last try was made: %v", ts.queries)
		}
	}
}

// The other names are asked in both forms, but one another Library show
// carries is not asked with a running number.
func TestLastTry_OtherNames(t *testing.T) {
	for _, c := range []struct {
		name   string
		shared bool
		want   []string
	}{
		{"own", false, []string{"Copper Valley S01E02", "dou no tani S01E02", "Copper Valley 02", "dou no tani 02"}},
		{"shared", true, []string{"Copper Valley S01E02", "dou no tani S01E02", "Copper Valley 02"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts := &tvServer{answer: func(url.Values) []string { return nil }}
			cl := New(Config{URL: ts.start(t), Format: "newznab", AllowLocal: true})
			ti := mediafiles.Title{Kind: "show", Name: "Copper Valley"}
			ep := &epSlot{ref: mediafiles.EpisodeRef{Season: 1, Episode: 2, Absolute: 2}}
			q := showQuery(ti, 1, ep)
			q.Aliases = []string{"Dou no Tani"}
			q.other.n = 1
			q.other.shared = func(_ context.Context, n string) (bool, bool) { return c.shared && n == "dou no tani", false }
			for _, lq := range lastTryQueries(context.Background(), ti, q, ep) {
				if _, _, err := cl.searchNamed(context.Background(), lq, lq.other.n); err != nil {
					t.Fatal(err)
				}
			}
			var got []string
			for _, a := range ts.queries {
				if a.Get("t") != "search" || a.Has("season") || a.Has("ep") {
					t.Errorf("not by words: %v", a)
				}
				got = append(got, a.Get("q"))
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("asked %q, want %q", got, c.want)
			}
		})
	}
}

// A Source that fails only the last try is not paused; one that says it is
// asked too much is.
func TestLastTry_FailingSource(t *testing.T) {
	for _, c := range []struct {
		status int
		paused bool
	}{{http.StatusInternalServerError, false}, {http.StatusTooManyRequests, true}} {
		srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("t") {
			case "caps":
				_, _ = w.Write([]byte(tvCaps))
			case "search":
				w.WriteHeader(c.status)
			default:
				_, _ = w.Write([]byte(tvRSS()))
			}
		})
		f := seedShow(t, srv.URL+"/api", nil)
		j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
		var src domain.Source
		if err := database.Get(context.Background(), f.s.Read(), "sources", f.srcID, &src); err != nil {
			t.Fatal(err)
		}
		if j.State != "done" || (src.State == "paused") != c.paused || f.state(t, "S01E02") != mediafiles.SlotWanted {
			t.Errorf("%d: job %s, Source %s, Slot %s", c.status, j.State, src.State, f.state(t, "S01E02"))
		}
	}
}
