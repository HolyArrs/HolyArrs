package sources

import (
	"context"
	"slices"
	"strconv"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// An answer a Source sent that is taken for another title is not judged or
// picked automatically. A Choose a release search still keeps it, apart from
// the other Releases, so a person can see why and pick it all the same.

const (
	// leftOutKey marks such a Release in what is stored as parsed from it.
	leftOutKey  = "left_out"
	leftOutRule = "left_out"

	// A site that ignores ids answers every search with its newest releases,
	// so what is kept is capped, for each Source and in all.
	maxLeftOutPerSource = 20
	maxLeftOut          = 50

	leftOutOtherID = "the Source's id for it is another title's"
	leftOutNoName  = "the Source sent it for this search, but nothing shows it is this title"
)

// personTally is the tally of a season or album search: nil for one HolyArrs
// runs on its own, and keeping the answers for a Choose a release search.
func personTally(hand, show bool) *dropTally {
	if !hand && !show {
		return nil
	}
	return &dropTally{keep: show}
}

// drop counts answers a Client leaves out, and keeps them when asked to.
func (d *dropTally) drop(items []Item) {
	d.add("", len(items))
	if d == nil || !d.keep {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.items = append(d.items, items...)
}

// hold keeps a Client's left-out answers with the Source that sent them.
func (d *dropTally) hold(src domain.Source, cfg Config, items []Item) {
	if d == nil || !d.keep || len(items) == 0 {
		return
	}
	keys := secretValues(cfg)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, it := range items {
		it.LeftOut = true
		d.found = append(d.found, found{src: src, item: it, keys: keys})
	}
}

// leftOut gives the answers to keep and how many there are in all: each one
// once, and none that another search of the same run listed as the title's.
func (d *dropTally) leftOut(kept []found) (out []found, n int) {
	if d == nil {
		return nil, 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	per := map[int64]int{}
	for _, f := range dedupe(slices.Concat(kept, d.found)) {
		if !f.item.LeftOut {
			continue
		}
		n++
		if len(out) < maxLeftOut && per[f.src.ID] < maxLeftOutPerSource {
			per[f.src.ID]++
			out = append(out, f)
		}
	}
	return out, n
}

// leftOutWhy says why an answer was left out.
func leftOutWhy(ti mediafiles.Title, it Item) string {
	other, same := false, false
	for _, id := range [][2]string{
		{strings.TrimLeft(strings.TrimPrefix(ti.SourceIDs["imdb"], "tt"), "0"), it.IMDb},
		{ti.SourceIDs["tmdb"], positive(it.TMDb)},
		{ti.SourceIDs["tvdb"], positive(it.TVDB)},
	} {
		if id[0] == "" || id[1] == "" {
			continue
		}
		same = same || id[0] == id[1]
		other = other || id[0] != id[1]
	}
	if other && !same {
		return leftOutOtherID
	}
	return leftOutNoName
}

// positive is n as text, "" for none.
func positive(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// leftOutJudged is what is stored of left-out answers: what their names say,
// and a refusal with the reason, so picking one needs force.
func leftOutJudged(ti mediafiles.Title, all []found) ([]mediafiles.ReleaseFacts, []mediafiles.Verdict) {
	rels := make([]mediafiles.ReleaseFacts, len(all))
	vs := make([]mediafiles.Verdict, len(all))
	for i, f := range all {
		p := parseItem(f.item, releasename.Hints{Size: f.item.Size, Show: ti.Kind == "show", Music: ti.Kind == "artist",
			MultiLanguages: f.src.MultiLanguages, NoLanguage: f.src.NoLanguageLanguages})
		rels[i] = mediafiles.ReleaseFacts{Name: f.item.Title, Parse: p, Size: f.item.Size, Protocol: f.item.Protocol, Seeders: f.item.Seeders,
			PublishedAt: f.item.Published, InfoHash: f.item.InfoHash, SourcePriority: f.src.Priority, Freeleech: f.item.Freeleech}
		vs[i] = mediafiles.Verdict{Outcome: "refused", Reasons: []mediafiles.Reason{matchFail(leftOutRule, leftOutWhy(ti, f.item))}}
	}
	return rels, vs
}

// storeLeftOut puts what a search left out into its result: the count, and for
// a Choose a release search the Releases themselves, matched to no Slot.
func (s *Searcher) storeLeftOut(ctx context.Context, by domain.Actor, jobID *int64, slotID int64, ti mediafiles.Title, kept []found, d *dropTally,
	result map[string]any) error {
	dropped, sources := d.total()
	if dropped == 0 {
		return nil
	}
	result["dropped"], result["dropped_sources"] = dropped, sources
	if !d.keep {
		return nil
	}
	out, n := d.leftOut(kept)
	result["left_out"] = n
	rels, vs := leftOutJudged(ti, out)
	_, err := s.storeAll(ctx, by, jobID, "hand_search", slotID, out, rels, vs, true)
	return err
}

// leftOutViews shows a release check's left-out answers, numbered after the
// after releases it lists.
func leftOutViews(ti mediafiles.Title, all []found, after int) []ReleaseView {
	rels, vs := leftOutJudged(ti, all)
	views := make([]ReleaseView, len(all))
	for i, f := range all {
		x := domain.Release{ID: int64(after + i + 1), SourceID: f.src.ID, Name: f.item.Title, Protocol: f.item.Protocol, Size: f.item.Size,
			Seeders: f.item.Seeders, Peers: f.item.Peers, State: "refused", FoundBy: "hand_search", Parsed: toMap(rels[i].Parse), Verdict: toMap(vs[i])}
		if !f.item.Published.IsZero() {
			p := f.item.Published
			x.PublishedAt = &p
		}
		views[i] = releaseView(x)
		views[i].SourceName = f.src.Name
	}
	return views
}

// checkLeftOut gives the releases a check left out; none when it is not kept.
func (s *Searcher) checkLeftOut(jobID int64) []ReleaseView {
	r, ok := s.checks.get(jobID)
	if !ok {
		return nil
	}
	return r.leftOut
}
