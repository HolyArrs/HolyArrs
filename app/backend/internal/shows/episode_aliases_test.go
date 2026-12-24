package shows

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func aliasItem(id int64, season, episode int, name, day string) mediafiles.Item {
	it := mediafiles.Item{ID: id, Numbers: mediafiles.Numbers{Season: &season, Episode: &episode}}
	if name != "" {
		it.Name = &name
	}
	if day != "" {
		it.AirDay = &day
	}
	return it
}

// officeHere is the end of The Office season 4 as TMDB keeps it: the last
// episode is one double-length episode. TheTVDB lists it as two.
func officeHere() []mediafiles.Item {
	return []mediafiles.Item{
		aliasItem(13, 4, 13, "Night Out", "2008-05-01"),
		aliasItem(14, 4, 14, "Goodbye Toby", "2008-05-08"),
		aliasItem(51, 5, 1, "Weight Loss", "2008-09-25"),
	}
}

func officeOld() []OldNumbering {
	return []OldNumbering{
		{Season: 4, Number: 13, TVDBID: 413, AirDate: "2008-05-01", Title: "Night Out"},
		{Season: 4, Number: 14, TVDBID: 414, AirDate: "2008-05-08", Title: "Goodbye, Toby (1)"},
		{Season: 4, Number: 15, TVDBID: 415, AirDate: "2008-05-08", Title: "Goodbye, Toby (2)"},
		{Season: 5, Number: 1, TVDBID: 501, AirDate: "2008-09-25", Title: "Weight Loss"},
	}
}

// TheTVDB counts the two halves of one double-length episode apart: the
// second half is another name for the one episode here, and nothing else
// gets a number.
func TestPlanEpisodeAliasesSplitEpisode(t *testing.T) {
	plan, rep := PlanEpisodeAliases(officeHere(), officeOld())
	want := map[int64][]mediafiles.EpisodeAlias{14: {{Season: 4, Episode: 15, TVDBID: 415}}}
	if len(plan) != 1 || !slices.Equal(plan[14], want[14]) {
		t.Fatalf("aliases %+v, want %+v", plan, want)
	}
	if rep.Aliased != 1 || rep.Agreed != 3 || rep.Ambiguous != 0 || !strings.Contains(rep.Note(), "S04E15 on S04E14") {
		t.Fatalf("report %+v note %q", rep, rep.Note())
	}
}

// One of the old app's episodes lies in the specials here, found by the day
// it aired and its name.
func TestPlanEpisodeAliasesMovedToSpecial(t *testing.T) {
	here := []mediafiles.Item{
		aliasItem(1, 8, 20, "Brian & Stewie", "2010-05-16"),
		aliasItem(2, 0, 19, "Something, Something, Something, Dark Side", "2009-09-27"),
	}
	old := []OldNumbering{
		{Season: 8, Number: 20, TVDBID: 820, AirDate: "2010-05-16", Title: "Brian & Stewie"},
		{Season: 8, Number: 21, TVDBID: 67890, AirDate: "2009-09-27", Title: "Something, Something, Something, Dark Side"},
	}
	plan, _ := PlanEpisodeAliases(here, old)
	if len(plan) != 1 || !slices.Equal(plan[2], []mediafiles.EpisodeAlias{{Season: 8, Episode: 21, TVDBID: 67890}}) {
		t.Fatalf("aliases %+v", plan)
	}
}

// A number that is another episode's own is not made an alias, and nothing
// is made of an old episode that fits two.
func TestPlanEpisodeAliasesLeaveOutWhatIsNotCertain(t *testing.T) {
	// TMDB keeps a next episode at the number TheTVDB gives the second half.
	here := append(officeHere(), aliasItem(15, 4, 15, "Local Ad", "2008-05-15"))
	old := append(officeOld(), OldNumbering{Season: 4, Number: 16, TVDBID: 416, AirDate: "2008-05-15", Title: "Local Ad"})
	plan, rep := PlanEpisodeAliases(here, old)
	if want := []mediafiles.EpisodeAlias{{Season: 4, Episode: 16, TVDBID: 416}}; len(plan) != 1 || !slices.Equal(plan[15], want) {
		t.Fatalf("aliases %+v, want only S04E16 on the episode that moved up", plan)
	}
	if rep.Shadowed != 1 {
		t.Errorf("S04E15 names another episode here and must be left out: %+v", rep)
	}

	// Two episodes here of one name on one day: the old one fits both.
	twin := []mediafiles.Item{aliasItem(1, 1, 1, "Same", "2020-01-01"), aliasItem(2, 1, 2, "Same", "2020-01-01")}
	if plan, rep := PlanEpisodeAliases(twin, []OldNumbering{{Season: 1, Number: 3, AirDate: "2020-01-01", Title: "Same"}}); len(plan) != 0 || rep.Ambiguous != 1 {
		t.Fatalf("an old episode that fits two made aliases %+v %+v", plan, rep)
	}

	// Two old episodes of one name on one day that are not neighbours.
	one := []mediafiles.Item{aliasItem(1, 1, 1, "Same", "2020-01-01")}
	if plan, _ := PlanEpisodeAliases(one, []OldNumbering{{Season: 1, Number: 4, AirDate: "2020-01-01", Title: "Same"}, {Season: 1, Number: 7, AirDate: "2020-01-01", Title: "Same"}}); len(plan) != 0 {
		t.Fatalf("two old episodes apart made aliases %+v", plan)
	}

	// A name that only counts, or a day that differs, proves nothing.
	count := []mediafiles.Item{aliasItem(1, 1, 1, "Episode 1", "2020-01-01"), aliasItem(2, 1, 2, "", "2020-01-08")}
	if plan, rep := PlanEpisodeAliases(count, []OldNumbering{{Season: 2, Number: 1, AirDate: "2020-01-01", Title: "Episode 1"}, {Season: 2, Number: 2, AirDate: "2020-01-09", Title: "Second"}}); len(plan) != 0 || rep.Unmatched != 2 {
		t.Fatalf("counting names and other days made aliases %+v %+v", plan, rep)
	}
}

// An episode numbered in a chosen episode order already answers to the old
// app's number in that order; it is no alias.
func TestPlanEpisodeAliasesIgnoreAltNumbers(t *testing.T) {
	it := aliasItem(1, 1, 4, "Four", "2020-01-01")
	s, e := 1, 3
	it.Numbers.AltSeason, it.Numbers.AltEpisode = &s, &e
	plan, rep := PlanEpisodeAliases([]mediafiles.Item{it}, []OldNumbering{{Season: 1, Number: 3, AirDate: "2020-01-01", Title: "Four"}})
	if len(plan) != 0 || rep.Agreed != 1 {
		t.Fatalf("an alt number made an alias: %+v %+v", plan, rep)
	}
}

func officeShow(doubleAt int) metadata.Show {
	sh := metadata.Show{Source: "tmdb", Name: "The Office", Year: 2005, Status: "ended", IDs: map[string]string{"tmdb": "2316"},
		Seasons: []metadata.Season{{Number: 4, Name: "Season 4"}, {Number: 5, Name: "Season 5"}}}
	day := func(s string) *time.Time { return d(s) }
	sh.Episodes = []metadata.Episode{
		{Season: 4, Number: 13, Name: "Night Out", ID: "o413", AirDate: day("2008-05-01"), AirDay: "2008-05-01"},
		{Season: 4, Number: doubleAt, Name: "Goodbye Toby", ID: "o414", AirDate: day("2008-05-08"), AirDay: "2008-05-08"},
		{Season: 5, Number: 1, Name: "Weight Loss", ID: "o501", AirDate: day("2008-09-25"), AirDay: "2008-09-25"},
	}
	return sh
}

func aliasesOf(t *testing.T, s *database.Store, titleID int64) map[string][]mediafiles.EpisodeAlias {
	t.Helper()
	its, err := database.Select[mediafiles.Item](context.Background(), s.Read(), "items", "title_id = ? AND kind = 'episode'", titleID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]mediafiles.EpisodeAlias{}
	for _, it := range its {
		out[key(*it.Numbers.Season, *it.Numbers.Episode)] = it.Numbers.Aliases
	}
	return out
}

// The aliases are written, a second run leaves them as they are, and a
// refresh from the details source keeps them (they belong to the old app's
// list, which a refresh does not read) until the episode takes the number
// as its own.
func TestSetEpisodeAliasesKeptByRefresh(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	src := &fakeShows{}
	sh := officeShow(14)
	src.set(sh, "tmdb:2316")
	ti := seedShow(t, s, sh, library.SeasonsAll)
	svc := showService(s, metadata.ShowSources{"tmdb": src})

	rep, err := svc.SetEpisodeAliases(ctx, ti.ID, officeOld(), domain.System)
	if err != nil || rep.Aliased != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	want := []mediafiles.EpisodeAlias{{Season: 4, Episode: 15, TVDBID: 415}}
	if got := aliasesOf(t, s, ti.ID); !slices.Equal(got["S04E14"], want) || len(got["S04E13"]) != 0 || len(got["S05E01"]) != 0 {
		t.Fatalf("aliases %+v", got)
	}
	again, err := svc.SetEpisodeAliases(ctx, ti.ID, officeOld(), domain.System)
	if err != nil || again.Aliased != 1 {
		t.Fatalf("second run %+v %v", again, err)
	}

	if _, err := svc.RefreshShow(ctx, ti.ID, domain.System, nil); err != nil {
		t.Fatal(err)
	}
	if got := aliasesOf(t, s, ti.ID); !slices.Equal(got["S04E14"], want) {
		t.Fatalf("a refresh dropped the aliases: %+v", got)
	}

	// The source now numbers the double episode as TheTVDB does: the alias
	// is the episode's own number and goes.
	moved := officeShow(15)
	src.set(moved, "tmdb:2316")
	if _, err := svc.RefreshShow(ctx, ti.ID, domain.System, nil); err != nil {
		t.Fatal(err)
	}
	got := aliasesOf(t, s, ti.ID)
	if len(got["S04E15"]) != 0 {
		t.Fatalf("an alias equal to the episode's own number stayed: %+v", got)
	}
	// The list holds no stale S04E14 either.
	if _, ok := got["S04E14"]; ok {
		t.Fatalf("episode kept its old number: %+v", got)
	}
}
