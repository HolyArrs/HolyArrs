package shows

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// The names a person gives a season are kept, shown with the season, and
// checked against the show's other seasons.
func TestSetSeasonWords(t *testing.T) {
	svc, s, id, _, _, _ := tickShow(t)
	ctx := context.Background()
	words := func(n int) []string {
		ss, err := Seasons(ctx, s.Read(), id, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		got := ss[slices.IndexFunc(ss, func(x SeasonSummary) bool { return x.Number == n })].OtherNames
		// The title page reads them another way.
		infos, err := InfosOf(ctx, s.Read(), []mediafiles.Title{{Meta: database.Meta{ID: id}, Kind: "show"}})
		if err != nil || !slices.ContainsFunc(infos[id].Seasons, func(x SeasonSummary) bool { return x.Number == n && slices.Equal(x.OtherNames, got) }) {
			t.Fatalf("the title page has other names than %v: %v", got, err)
		}
		return got
	}
	if got := words(2); len(got) != 0 {
		t.Fatalf("a new season has names %v", got)
	}
	if err := svc.SetSeasonWords(ctx, id, 2, []string{" Big  Bang Mission ", ""}, domain.System); err != nil || !slices.Equal(words(2), []string{"Big Bang Mission"}) {
		t.Fatalf("%v, names %v", err, words(2))
	}
	if err := svc.SetSeasonWords(ctx, id, 1, []string{"big bang mission"}, domain.System); !errors.Is(err, library.ErrBadSeasonWords) || len(words(1)) != 0 {
		t.Errorf("another season's name: %v, %v", err, words(1))
	}
	if err := svc.SetSeasonWords(ctx, id, 9, []string{"Big Bang"}, domain.System); !errors.Is(err, library.ErrNoSuchSeason) {
		t.Errorf("a season the show lacks: %v", err)
	}
	if err := svc.SetSeasonWords(ctx, id, 2, nil, domain.System); err != nil || len(words(2)) != 0 {
		t.Errorf("clearing: %v, %v", err, words(2))
	}
}

// A refresh keeps them; details from another source drop them, as that source
// may count the seasons another way.
func TestSeasonWordsThroughRefreshAndSwitch(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	tmdb, maze := &fakeShows{}, &fakeShows{}
	sh := labShow("tmdb", "100")
	tmdb.set(sh, "tmdb:100")
	maze.set(labShow("tvmaze", "300"), "tvdb:200", "tvmaze:300")
	ti := seedShow(t, s, sh, library.SeasonsAll)
	svc := showService(s, metadata.ShowSources{"tmdb": tmdb, "tvmaze": maze})
	if err := svc.SetSeasonWords(ctx, ti.ID, 2, []string{"Big Bang Mission"}, domain.System); err != nil {
		t.Fatal(err)
	}
	words := func() []string {
		parts, err := mediafiles.PartsOfTitle(ctx, s.Read(), ti.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range parts {
			out = append(out, p.OtherNames...)
		}
		return out
	}
	if _, err := svc.RefreshShow(ctx, ti.ID, domain.System, nil); err != nil || !slices.Equal(words(), []string{"Big Bang Mission"}) {
		t.Fatalf("after a refresh: %v, %v", words(), err)
	}
	if _, err := svc.SwitchSource(ctx, ti.ID, "tvmaze", domain.System); err != nil || len(words()) != 0 {
		t.Fatalf("after a switch: %v, %v", words(), err)
	}
}
