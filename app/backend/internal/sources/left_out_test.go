package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// otherID marks a release as another movie's.
const otherID = `<torznab:attr name="tmdbid" value="1"/>`

// chooseParams is a Choose a release search: a person's, which picks nothing.
func chooseParams() map[string]any { return map[string]any{"by_hand": true, "choose": false} }

func storedReleases(t *testing.T, f fixture) []domain.Release {
	t.Helper()
	rels, err := database.Select[domain.Release](context.Background(), f.s.Read(), "releases", "1 = 1 ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	return rels
}

// assertApart checks a finished search kept n left-out releases apart from the
// others and counted total of them.
func assertApart(t *testing.T, f fixture, j domain.Job, n, total int) []domain.Release {
	t.Helper()
	ctx := context.Background()
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if got, _ := j.Result["left_out"].(float64); int(got) != total {
		t.Fatalf("left_out %v, want %d: %v", got, total, j.Result)
	}
	rels, count, err := leftOutOfJobs(ctx, f.s.Read(), []any{j.ID}, 0)
	if err != nil || len(rels) != n || count != total {
		t.Fatalf("left out %d listed, %d counted, want %d and %d: %v", len(rels), count, n, total, err)
	}
	for _, r := range rels {
		if r.State != "judged" && r.State != "refused" || len(r.MatchedSlotIDs) != 0 || !RefusedByRules(r) {
			t.Fatalf("%s: state %s, slots %v, verdict %v", r.Name, r.State, r.MatchedSlotIDs, r.Verdict)
		}
	}
	listed, _, err := releasesOfJobs(ctx, f.s.Read(), []any{j.ID}, nil, 0, 500, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range listed {
		if r.Parsed[leftOutKey] == true {
			t.Fatalf("%s is listed with the others", r.Name)
		}
	}
	return rels
}

// A movie: the other titles' releases are listed apart with their reason, and
// one can be picked by forcing it.
func TestLeftOut_Movie(t *testing.T) {
	site := &idSite{byID: notitleLatest, attrs: otherID}
	f := seed(t, serve(t, site.handler).URL+"/api")
	sr := &Searcher{Store: f.s}
	j := runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, chooseParams())
	rels := assertApart(t, f, j, len(notitleLatest), len(notitleLatest))
	if got := strings.Join(failReasons(rels[0]), " "); !strings.Contains(got, leftOutOtherID) {
		t.Fatalf("reason %q", got)
	}
	ctx := context.Background()
	var nf *NeedsForceError
	if _, err := sr.Choose(ctx, rels[0].ID, 0, false, domain.System); !errors.As(err, &nf) {
		t.Fatalf("picking without force: %v", err)
	}
	ch, err := sr.Choose(ctx, rels[0].ID, 0, true, domain.System)
	if err != nil || ch.SlotID != f.slotID || !ch.Forced {
		t.Fatalf("forced pick %+v %v", ch, err)
	}
	// Picked, it is one of the movie's releases and no longer left out.
	left, count, err := leftOutOfJobs(ctx, f.s.Read(), []any{j.ID}, 0)
	if err != nil || len(left) != len(notitleLatest)-1 || count != len(notitleLatest) {
		t.Fatalf("after the pick: %d listed, %d counted, %v", len(left), count, err)
	}
}

// The count shows beside other releases too.
func TestLeftOut_BesideOtherReleases(t *testing.T) {
	site := &idSite{byID: notitleLatest, attrs: otherID, byWords: []string{"Dune.Part.Two.2024.1080p.WEB-DL-GRP"}}
	// idSite numbers each answer's links from 0: the id answer gets its own, as two releases have.
	f := seed(t, serve(t, func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		site.handler(rec, r)
		body := rec.Body.String()
		if r.URL.Query().Get("tmdbid") != "" {
			body = strings.ReplaceAll(body, "http://src/", "http://by-id/")
		}
		_, _ = w.Write([]byte(body))
	}).URL+"/api")
	j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, chooseParams())
	assertApart(t, f, j, len(notitleLatest), len(notitleLatest))
	if got := len(storedReleases(t, f)); got != len(notitleLatest)+1 {
		t.Fatalf("%d releases stored", got)
	}
	ls := lastSearch(context.Background(), f.s.Read(), titleOf(t, f), nil)
	if ls == nil || ls.Found != 1 || ls.Dropped != len(notitleLatest) {
		t.Fatalf("last search %+v", ls)
	}
}

// A show: an episode's search and a season's keep them too.
func TestLeftOut_Show(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		if v.Get("t") == "caps" {
			_, _ = w.Write([]byte(tvCaps))
			return
		}
		rss := tvRSS()
		if v.Get("tvdbid") != "" {
			rss = strings.ReplaceAll(tvRSS("Other.Programme.S01E02.1080p.WEB-DL-GRP"), "</item>",
				`<torznab:attr name="tvdbid" value="1"/></item>`)
		}
		_, _ = w.Write([]byte(rss))
	}).URL + "/api"
	t.Run("episode", func(t *testing.T) {
		f := seedShow(t, url, nil)
		j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, chooseParams())
		assertApart(t, f.fixture, j, 1, 1)
	})
	t.Run("season", func(t *testing.T) {
		f := seedShow(t, url, nil)
		p := chooseParams()
		p["version_id"] = f.verID
		j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f.parts[1]}, p)
		assertApart(t, f.fixture, j, 1, 1)
	})
}

// Music: an album asked under its year can be answered with other albums.
func TestLeftOut_Music(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		if v.Get("t") == "caps" {
			_, _ = w.Write([]byte(strings.ReplaceAll(musicCaps, `<music-search available="yes" supportedParams="`,
				`<music-search available="yes" supportedParams="year,`)))
			return
		}
		rss := musicRSS(flac)
		if v.Get("year") != "" {
			rss = strings.ReplaceAll(musicRSS("Other Band - Other Record (2019) [FLAC]"), "http://src/", "http://by-year/")
		}
		_, _ = w.Write([]byte(rss))
	}).URL + "/api"
	f := seedArtist(t, url)
	j := f.albumJob(t, &Searcher{Store: f.s}, lta, chooseParams())
	rels := assertApart(t, f.fixture, j, 1, 1)
	if got := strings.Join(failReasons(rels[0]), " "); !strings.Contains(got, leftOutNoName) {
		t.Fatalf("reason %q", got)
	}
}

// A site that answers with everything it has cannot flood the list.
func TestLeftOut_Capped(t *testing.T) {
	names := make([]string, maxLeftOutPerSource+10)
	for i := range names {
		names[i] = fmt.Sprintf("Some.Other.Film.%d.2019.1080p.WEB-DL-GRP", i)
	}
	site := &idSite{byID: names, attrs: otherID}
	f := seed(t, serve(t, site.handler).URL+"/api")
	j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, chooseParams())
	assertApart(t, f, j, maxLeftOutPerSource, len(names))

	// Several Sources together are capped in all.
	d := &dropTally{keep: true}
	for src := int64(1); src <= 4; src++ {
		items := make([]Item, 30)
		for i := range items {
			items[i] = Item{Title: fmt.Sprintf("Film.%d.%d", src, i), Protocol: "torrent", Link: fmt.Sprintf("http://src/%d/%d", src, i)}
		}
		d.hold(domain.Source{ID: src}, Config{}, items)
	}
	if out, n := d.leftOut(nil); len(out) != maxLeftOut || n != 120 {
		t.Fatalf("%d listed of %d", len(out), n)
	}
}

// A search HolyArrs runs on its own counts them as before and keeps none.
func TestLeftOut_AutomaticSearchUnchanged(t *testing.T) {
	site := &idSite{byID: notitleLatest, attrs: otherID}
	f := seed(t, serve(t, site.handler).URL+"/api")
	j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, nil)
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if _, ok := j.Result["left_out"]; ok {
		t.Fatalf("result %v", j.Result)
	}
	if n, _ := j.Result["dropped"].(float64); int(n) != len(notitleLatest) {
		t.Fatalf("result %v", j.Result)
	}
	if rels := storedReleases(t, f); len(rels) != 0 {
		t.Fatalf("%d releases stored", len(rels))
	}
	if st := slotState(t, f).State; st != mediafiles.SlotWanted {
		t.Fatalf("slot %s", st)
	}
}

// A check before the movie is added lists them too, picked with force.
func TestLeftOut_ReleaseCheck(t *testing.T) {
	site := &idSite{byID: notitleLatest, attrs: otherID}
	f := seed(t, serve(t, site.handler).URL+"/api")
	sr := &Searcher{Store: f.s}
	j := runKind(t, f, sr, jobs.KindReleaseCheck, nil, checkParams(t, f))
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	views, ok := sr.CheckResult(j.ID)
	out := sr.checkLeftOut(j.ID)
	if !ok || len(views) != 0 || len(out) != len(notitleLatest) || !out[0].NeedsForce || out[0].SourceName != "Test" {
		t.Fatalf("views %+v, left out %+v", views, out)
	}
	var nf *NeedsForceError
	if _, err := sr.CheckPick(context.Background(), j.ID, out[0].ID, titleOf(t, f), false, domain.System); !errors.As(err, &nf) {
		t.Fatalf("picking without force: %v", err)
	}
	if _, err := sr.CheckPick(context.Background(), j.ID, out[0].ID, titleOf(t, f), true, domain.System); err != nil {
		t.Fatal(err)
	}
}
