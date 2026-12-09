package shows

import (
	"context"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestSeasonFollowsEpisode(t *testing.T) {
	svc, s, _, _ := addShowService(t)
	ctx := context.Background()
	addShowFolder(t, s)
	id, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSeason(ctx, id, 1, false, domain.System); err != nil {
		t.Fatal(err)
	}
	seasonOn := func(n int) bool {
		t.Helper()
		ss, err := Seasons(ctx, s.Read(), id, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range ss {
			if x.Number == n {
				return x.KeepUpToDate
			}
		}
		t.Fatalf("no season %d", n)
		return false
	}
	tick := func(ep string, keep bool) {
		t.Helper()
		item := episodes(t, s, id)[ep].ItemID
		if _, err := svc.SetEpisode(ctx, item, keep, domain.System); err != nil {
			t.Fatal(err)
		}
		if err := svc.SeasonFollowsEpisode(ctx, item, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	// One episode ticked in a season that is off: the season goes on, its other episode stays off.
	tick("S01E02", true)
	if eps := episodes(t, s, id); !seasonOn(1) || eps["S01E01"].Keep || !eps["S01E02"].Keep {
		t.Fatalf("after ticking S01E02: season on %v, episodes %+v", seasonOn(1), eps)
	}
	// Another tick leaves it on; unticking one of two leaves it on.
	tick("S01E01", true)
	tick("S01E02", false)
	if !seasonOn(1) {
		t.Fatal("season 1 went off with S01E01 still kept")
	}
	// Unticking the last kept episode switches the season off.
	tick("S01E01", false)
	if seasonOn(1) {
		t.Fatal("season 1 stayed on with nothing kept")
	}
	// The other season is left alone.
	if !seasonOn(2) {
		t.Fatal("season 2 changed")
	}
}
