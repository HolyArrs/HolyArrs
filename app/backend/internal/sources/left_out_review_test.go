package sources

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A left-out release that was turned down, or whose group is blocked, says so:
// one confirm must not send it again unsaid.
func TestLeftOut_SaysTurnedDownAndBlocked(t *testing.T) {
	site := &idSite{byID: notitleLatest, attrs: otherID}
	f := seed(t, serve(t, site.handler).URL+"/api")
	sr := &Searcher{Store: f.s}
	ctx := context.Background()
	search := func() []domain.Release {
		j := runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, chooseParams())
		return assertApart(t, f, j, len(notitleLatest), len(notitleLatest))
	}
	first := search()
	if _, err := sr.Choose(ctx, first[0].ID, 0, true, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := sr.TurnDownFor(ctx, first[0].ID, f.slotID, "wrong film", domain.System); err != nil {
		t.Fatal(err)
	}
	fallbackRules(t, f, f.slotID, func(b *mediafiles.PickRulesBody) { b.BlockedGroups = []string{"GRP"} })
	for _, r := range search() {
		why := strings.Join(failReasons(r), " | ")
		turned, blocked := strings.Contains(why, "turned down for this Slot"), strings.Contains(why, "is blocked in these Pick rules")
		if turned != (r.Name == first[0].Name) || !blocked || !strings.Contains(why, leftOutOtherID) {
			t.Fatalf("%s: %q", r.Name, why)
		}
	}
}

// A name kept as left out is no evidence for the fake-listing check.
func TestLeftOut_NoFakeEvidence(t *testing.T) {
	site := &idSite{byID: notitleLatest, attrs: otherID}
	f := seed(t, serve(t, site.handler).URL+"/api")
	sr := &Searcher{Store: f.s}
	ctx := context.Background()
	j := runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, chooseParams())
	assertApart(t, f, j, len(notitleLatest), len(notitleLatest))
	const hash = "0123456789012345678901234567890123456789"
	if err := f.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE releases SET info_hash = ?", hash)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := sr.hashesKept(ctx, map[string][]int{hash: {0}}); len(got) != 0 {
		t.Fatalf("kept %+v", got)
	}
}

// Over the cap, the newest Job's releases are listed, not crowded out.
func TestLeftOut_NewestJobsFirst(t *testing.T) {
	names := make([]string, maxLeftOutPerSource)
	for i := range names {
		names[i] = fmt.Sprintf("Some.Other.Film.%d.2019.1080p.WEB-DL-GRP", i)
	}
	site := &idSite{byID: names, attrs: otherID}
	var run atomic.Int32
	f := seed(t, serve(t, func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		site.handler(rec, r)
		body := strings.ReplaceAll(rec.Body.String(), "http://src/", fmt.Sprintf("http://run%d/", run.Load()))
		_, _ = w.Write([]byte(body))
	}).URL+"/api")
	sr := &Searcher{Store: f.s}
	var ids []any
	var newest int64
	for range 3 {
		run.Add(1)
		j := runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, chooseParams())
		ids, newest = append(ids, j.ID), j.ID
	}
	rels, _, err := leftOutOfJobs(context.Background(), f.s.Read(), ids, 0)
	if err != nil || len(rels) != maxLeftOut {
		t.Fatalf("%d listed, %v", len(rels), err)
	}
	n := len(slices.DeleteFunc(rels, func(r domain.Release) bool { return r.JobID == nil || *r.JobID != newest }))
	if n != maxLeftOutPerSource {
		t.Fatalf("%d of the newest search listed", n)
	}
}

// The older apps' API lists no left-out release.
func TestLeftOut_NotInReleasesOfJobs(t *testing.T) {
	site := &idSite{byID: notitleLatest, attrs: otherID}
	f := seed(t, serve(t, site.handler).URL+"/api")
	j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, chooseParams())
	rels, err := ReleasesOfJobs(context.Background(), f.s.Read(), []int64{j.ID}, nil)
	if err != nil || len(rels) != 0 {
		t.Fatalf("%d releases, %v", len(rels), err)
	}
}

// Season and album searches HolyArrs runs on its own keep none.
func TestLeftOut_AutomaticSeasonAndAlbumUnchanged(t *testing.T) {
	check := func(t *testing.T, f fixture, j domain.Job) {
		t.Helper()
		if j.State != "done" {
			t.Fatalf("job %s %+v", j.State, j.Error)
		}
		if _, ok := j.Result["left_out"]; ok {
			t.Fatalf("result %v", j.Result)
		}
		for _, r := range storedReleases(t, f) {
			if r.Parsed[leftOutKey] == true {
				t.Fatalf("%s was kept", r.Name)
			}
		}
	}
	t.Run("season", func(t *testing.T) {
		f := seedShow(t, serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("t") == "caps" {
				_, _ = w.Write([]byte(tvCaps))
				return
			}
			_, _ = w.Write([]byte(strings.ReplaceAll(tvRSS("Other.Programme.S01E02.1080p.WEB-DL-GRP"), "</item>",
				`<torznab:attr name="tvdbid" value="1"/></item>`)))
		}).URL+"/api", nil)
		check(t, f.fixture, runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f.parts[1]},
			map[string]any{"version_id": f.verID}))
	})
	t.Run("album", func(t *testing.T) {
		f := seedArtist(t, serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("t") == "caps" {
				_, _ = w.Write([]byte(musicCaps))
				return
			}
			_, _ = w.Write([]byte(musicRSS("Other Band - Other Record (2019) [FLAC]")))
		}).URL+"/api")
		check(t, f.fixture, f.albumJob(t, &Searcher{Store: f.s}, lta, nil))
	})
}
