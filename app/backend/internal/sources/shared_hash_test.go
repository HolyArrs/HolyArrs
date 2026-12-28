package sources

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestSharedHash_Names(t *testing.T) {
	for _, tc := range []struct {
		a, b      string
		unrelated bool
	}{
		{"Copper.Valley.S01E01.1080p.WEB-DL-QUILL", "Copper Valley S01E01 720p HDTV x264-OXBOW EZTV", false},
		{"Copper.Valley.S01.1080p.WEB-DL-QUILL", "Copper.Valley.S01E01.1080p.WEB-DL-QUILL", false},
		{"Copper.Valley.S01-S03.1080p", "Copper.Valley.S02.1080p", false},
		{"The.Innocent.S01.1080p", "Innocent.S01.1080p", false},
		{"Copper.Valley.S01E01E02.1080p", "Copper.Valley.S01E02.1080p", false},
		{"Copper.Valley.S01E01.1080p", "Copper.Valley.S01E02.1080p", true},
		{"Copper.Valley.S01.1080p", "Copper.Valley.S02.1080p", true},
		{"Copper.Valley.S03.1080p", "Iron.Harbor.S03.1080p", true},
		{"Glass.Orchard.2019.1080p", "Iron.Harbor.2019.1080p", true},
		{"Night.Desk.2024.01.01.1080p", "Night.Desk.2024.01.02.1080p", true},
		{"[Grp] Copper Valley - 05 [1080p]", "[Grp] Copper Valley - 06 [1080p]", true},
	} {
		a, b := releasename.Parse(tc.a, releasename.Hints{}), releasename.Parse(tc.b, releasename.Hints{})
		if got := unrelatedNames(a, b); got != tc.unrelated || unrelatedNames(b, a) != tc.unrelated {
			t.Errorf("%q and %q: unrelated %v, want %v", tc.a, tc.b, got, tc.unrelated)
		}
	}
}

// The names dedupe leaves out count, and a torrent without one passes.
func TestSharedHash_Refuse(t *testing.T) {
	const name = "Copper.Valley.S01E01.1080p.WEB-DL.H.264-QUILL"
	two := []string{"Iron.Harbor.S02E01.1080p", "Glass.Orchard.S01E01.1080p"}
	for _, tc := range []struct {
		what    string
		others  []string
		refused bool
	}{
		{"alone", nil, false},
		{"one other name, as under a translated title", two[:1], false},
		{"the same title again and again", []string{"Copper.Valley.S01E01.720p", "Copper Valley S01E01 EZTV", "Iron.Harbor.S02E01"}, false},
		{"two other names", two, true},
	} {
		f := seed(t, "http://src")
		all := dedupe(append([]found{{src: domain.Source{ID: f.srcID}, item: Item{Title: name, Protocol: "torrent", InfoHash: liveHash}}},
			func() (out []found) {
				for _, n := range tc.others {
					out = append(out, found{src: domain.Source{ID: f.srcID}, item: Item{Title: n, Protocol: "torrent", InfoHash: liveHash}})
				}
				return out
			}()...))
		vs := []mediafiles.Verdict{{Passed: true, Outcome: "passed"}}
		(&Searcher{Store: f.s}).refuseSharedHash(context.Background(), all, vs)
		if len(all) != 1 || vs[0].Passed == tc.refused {
			t.Errorf("%s: %d kept, passed %v, want refused %v", tc.what, len(all), vs[0].Passed, tc.refused)
		}
	}
}

// Names an earlier search kept count: nothing is picked by itself, and a
// person can still take the release.
func TestSharedHash_Search(t *testing.T) {
	const hash = liveHash
	lf := &liveFeed{}
	listing := func(name string) string { return item(name, time.Now().Add(-2*time.Hour), 50, hash) }
	lf.set(feedOf(listing("Iron.Harbor.2019.1080p.WEB-DL")))
	m := seed(t, lf.url(t))
	sr := withDownloads(&Searcher{Store: m.s})
	subject := &domain.Subject{Type: "slot", ID: m.slotID}
	look := map[string]any{"by_hand": true, "choose": false}
	runKind(t, m, sr, jobs.KindSearchSlot, subject, look)
	lf.set(feedOf(listing(web1080)))
	runKind(t, m, sr, jobs.KindSearchSlot, subject, look)
	if r := relByName(t, m, web1080); hasCode(r, "hard.shared_hash") {
		t.Fatalf("two names are enough: %v", reasonCodes(r))
	}
	lf.set(feedOf(listing(web1080), listing("Glass.Orchard.2021.1080p.WEB-DL")))
	runKind(t, m, sr, jobs.KindSearchSlot, subject, map[string]any{"by_hand": true})
	rel := relByName(t, m, web1080)
	if !hasCode(rel, "hard.shared_hash") || rel.State != "refused" || slotState(t, m).State == mediafiles.SlotChosen {
		t.Fatalf("picked: %s %v", rel.State, reasonCodes(rel))
	}
	var force *NeedsForceError
	if _, err := sr.Choose(context.Background(), rel.ID, m.slotID, false, domain.System); !errors.As(err, &force) {
		t.Fatalf("by hand: %v", err)
	}
	if _, err := sr.Choose(context.Background(), rel.ID, m.slotID, true, domain.System); err != nil {
		t.Fatalf("by hand, anyway: %v", err)
	}
	// The next look gets the one name alone: the refusal stays.
	m2 := seed(t, lf.url(t))
	sr2 := withDownloads(&Searcher{Store: m2.s})
	sub2 := &domain.Subject{Type: "slot", ID: m2.slotID}
	for _, name := range []string{"Iron.Harbor.2019.1080p.WEB-DL", web1080} {
		lf.set(feedOf(listing(name)))
		runKind(t, m2, sr2, jobs.KindSearchSlot, sub2, look)
	}
	lf.set(feedOf(listing(web1080), listing("Glass.Orchard.2021.1080p.WEB-DL")))
	runKind(t, m2, sr2, jobs.KindSearchSlot, sub2, look)
	lf.set(feedOf(listing(web1080)))
	runKind(t, m2, sr2, jobs.KindSearchSlot, sub2, look)
	if r := relByName(t, m2, web1080); !hasCode(r, "hard.shared_hash") {
		t.Fatalf("forgotten: %v", reasonCodes(r))
	}
}
