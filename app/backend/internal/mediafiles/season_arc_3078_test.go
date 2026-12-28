package mediafiles

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// arcs is the reporter's show: seasons of 6, 13, 11 and 8 episodes, with two
// arcs that each run over two seasons.
func arcs() (TitleRef, []EpisodeRef) {
	t := TitleRef{ID: 2, Name: "Super Dragon Ball Heroes", Kind: "show"}
	part := func(n int, name string, w ...SeasonWord) Part { p := season(n, name); p.OtherNames = w; return p }
	t.NameSeasons([]Part{
		part(1, "Prison Planet Arc", SeasonWord{"Universe Mission", 0}), part(2, "Universal Conflict Arc", SeasonWord{"Universe Mission", 7}),
		part(3, "Universe Creation Arc", SeasonWord{"Big Bang Mission", 0}), part(4, "New Space-Time War Arc", SeasonWord{"Big Bang Mission", 12})})
	var eps []EpisodeRef
	for s, n := range []int{6, 13, 11, 8} {
		for e := 1; e <= n; e++ {
			eps = append(eps, EpisodeRef{ItemID: int64(len(eps) + 1), Season: s + 1, Episode: e, Absolute: len(eps) + 1})
		}
	}
	return t, eps
}

func labels(eps []EpisodeRef) string {
	var out []string
	for _, e := range eps {
		out = append(out, e.Label())
	}
	return strings.Join(out, " ")
}

func TestArcOverTwoSeasons3078(t *testing.T) {
	show, eps := arcs()
	const s = "Super Dragon Ball Heroes "
	for name, want := range map[string]string{
		"[Desu is dead] " + s + "Big Bang Mission Episode 5 (SDBH Episode 25) [1080p]": "S03E05",
		"[Desu] " + s + "Big Bang Mission - 11 [1080p]":                                "S03E11",
		"[Desu] " + s + "Big Bang Mission - 12v2 [1080p]":                              "S04E01",
		"[Desu] " + s + "Big Bang Mission-19 [1080p]":                                  "S04E08",
		"[Desu] " + s + "Big Bang Mission - 20 [1080p]":                                "", // past the end
		"[Desu] " + s + "Big Bang Mission 12-14 [1080p]":                               "S04E01 S04E02 S04E03",
		"[Desu] " + s + "Big Bang Mission 11-12 [1080p]":                               "", // over two seasons
		"[Desu] " + s + "Big Bang Mission S04E01 [1080p]":                              "S04E01",
		"[Desu] " + s + "Big Bang Mission S01E12 [1080p]":                              "S04E01",
		"[Desu] " + s + "Big Bang Mission S01E12E13 [1080p]":                           "",
		"[Desu] " + s + "Big Bang Mission S05E01 [1080p]":                              "",
		"[Desu] " + s + "Big Bang Mission - 3rd Season 01 [1080p]":                     "",
		"[Desu] " + s + "Universe Mission - 09 [1080p]":                                "S02E03",
		"[Desu] " + s + "Universe Mission-01~06 [1080p]":                               "S01E01 S01E02 S01E03 S01E04 S01E05 S01E06",
	} {
		lib := []TitleRef{show}
		p := ParseForLibrary(name, releasename.Hints{Show: true}, lib)
		var found []EpisodeRef
		if MatchTitle(p, lib).Title != nil {
			found, _ = MatchEpisodes(p, OrderAired, eps)
		}
		if got := labels(found); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
		// A file of the name is the same episode, however the others count.
		for _, by := range []Numbering{NumberingUnsure, NumberingBySeason, NumberingByRunning} {
			found, _ := MatchEpisodes(ParseForShow(name+".mkv", releasename.Hints{}, show, nil, OrderAired, eps, by), OrderAired, eps)
			if got := labels(found); got != want {
				t.Errorf("file %s, numbering %d: %q, want %q", name, by, got, want)
			}
		}
	}
	// The whole arc is both seasons; without the first one's name it is not known.
	lib := []TitleRef{show}
	if p := ParseForLibrary("[Desu] "+s+"Big Bang Mission [1080p]", releasename.Hints{Show: true}, lib); p.Show == nil || !slices.Equal(p.Show.Seasons, []int{3, 4}) {
		t.Errorf("whole arc: %+v", p.Show)
	}
	// Other leftovers after the name are not the whole arc, nor the show's own
	// numbers.
	for _, rest := range []string{"[05]", "(05)", "1x05", "E12E13", "Final - 05", "OVA - 01", "SP1", "(01-11)", "(12-19)", "S03", "Season 4", "2020-02-23"} {
		name := "[Desu] " + s + "Big Bang Mission " + rest + " [1080p]"
		if p := ParseForLibrary(name, releasename.Hints{Show: true}, lib); MatchTitle(p, lib).Title != nil {
			t.Errorf("%s: read as %+v", name, p.Show)
		}
		if found, _ := MatchEpisodes(ParseForShow(name+".mkv", releasename.Hints{}, show, nil, OrderAired, eps, NumberingUnsure), OrderAired, eps); len(found) > 0 && !strings.HasPrefix(rest, "S0") && rest != "Season 4" { // those give a season themselves
			t.Errorf("file %s: %s", name, labels(found))
		}
	}
	delete(lib[0].SeasonWords, 3)
	for _, name := range []string{"[Desu] " + s + "Big Bang Mission [1080p]", "[Desu] " + s + "Big Bang Mission - 05 [1080p]"} {
		if p := ParseForLibrary(name, releasename.Hints{Show: true}, lib); MatchTitle(p, lib).Title != nil {
			t.Errorf("%s: read as %+v", name, p.Show)
		}
	}
}

// A season number that is not the named season's is left alone when a person
// gave the name; a name of the details source still wins over it.
func TestSeasonMarkAfterName3078(t *testing.T) {
	show := heroes()
	for name, want := range map[string]int{
		"Super Dragon Ball Heroes Big Bang Mission S04E01 1080p":      0,
		"Super Dragon Ball Heroes Big Bang Mission S01E05 1080p":      3,
		"Super Dragon Ball Heroes Big Bang Mission S03E05 1080p":      3,
		"Super Dragon Ball Heroes Universe Creation Arc S02E05 1080p": 3,
	} {
		lib := []TitleRef{show}
		p, got := ParseForLibrary(name, releasename.Hints{Show: true}, lib), 0
		if MatchTitle(p, lib).Title != nil {
			got = p.Show.Seasons[0]
		}
		if got != want {
			t.Errorf("%s: season %d, want %d", name, got, want)
		}
	}
}

// A name that gives the season's number as well means the same episode in a
// search and as a file, also when release names number the season another way:
// the season a person said, else the one release names mean.
func TestSeasonNumberAndName3078(t *testing.T) {
	typed, eps := arcs()
	for i := range eps {
		switch e := &eps[i]; {
		case e.Season == 2 && e.Episode > 7:
			e.AltSeason, e.AltEpisode = 3, e.Episode-7
		case e.Season > 2:
			e.AltSeason, e.AltEpisode = e.Season+1, e.Episode
		}
	}
	source := TitleRef{ID: 2, Name: typed.Name, Kind: "show", SeasonNames: map[int]string{3: "Big Bang Mission"}}
	const name = "Super Dragon Ball Heroes Big Bang Mission S03E05 1080p"
	for want, show := range map[string]TitleRef{"S03E05": typed, "S02E12": source} {
		search, _ := MatchEpisodes(ParseForLibrary(name, releasename.Hints{Show: true}, []TitleRef{show}), OrderAired, eps)
		file, _ := MatchEpisodes(ParseForShow(name+".mkv", releasename.Hints{}, show, nil, OrderAired, eps, NumberingUnsure), OrderAired, eps)
		if labels(search) != want || labels(file) != want {
			t.Errorf("search %q, file %q, want %q", labels(search), labels(file), want)
		}
	}
}

// Files of a pack that release names number another way are the season's own
// when only those were grabbed.
func TestNamedSeasonNumberedAnotherWay3078(t *testing.T) {
	show := TitleRef{ID: 1, Name: "Some Show", Kind: "show", SeasonNames: map[int]string{2: "Rising"}}
	var eps []EpisodeRef
	for i := 1; i <= 24; i++ {
		e := EpisodeRef{ItemID: int64(i), Season: 1, Episode: i, Absolute: i}
		if i > 12 {
			e.AltSeason, e.AltEpisode = 2, i-12
		}
		eps = append(eps, e)
	}
	for i := 1; i <= 12; i++ {
		eps = append(eps, EpisodeRef{ItemID: int64(100 + i), Season: 2, Episode: i, Absolute: 24 + i, AltSeason: 3, AltEpisode: i})
	}
	var files []string
	for i := 1; i <= 12; i++ {
		files = append(files, fmt.Sprintf("[G] Some Show Rising - %02d [1080p].mkv", i))
	}
	for what, c := range map[string]struct {
		wanted func(int64) bool
		want   string
	}{
		"the season":       {func(id int64) bool { return id > 100 }, "S02E05"},
		"the other count":  {func(id int64) bool { return id > 12 && id <= 24 }, ""},
		"the whole show":   {func(int64) bool { return true }, ""},
		"nothing is known": {nil, ""},
	} {
		by := NumberingOf(files, show, nil, OrderAired, eps, c.wanted)
		p := ParseForShow(files[4], releasename.Hints{}, show, nil, OrderAired, eps, by)
		got := ""
		if MatchTitle(p, []TitleRef{show}).Title != nil {
			found, _ := MatchEpisodes(p, OrderAired, eps)
			got = labels(found)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", what, got, c.want)
		}
	}
}

func TestEpisodeNamed3078(t *testing.T) {
	eps := []EpisodeRef{
		{Season: 2, Episode: 1, Name: "Flash! Two Sword Style"}, {Season: 2, Episode: 2, Name: "On the East Sea Road"}, {Season: 2, Episode: 3, Name: "TBA"},
		{Season: 2, Episode: 4, Name: "アナ×デ×ワナ"}, {Season: 2, Episode: 5, Name: "Episodio 5"}, {Season: 2, Episode: 6, Name: "For the Title of Strongest: Aoshi's New Conflict"},
		{Season: 2, Episode: 7, Name: "Change Tears to Courage"},
	}
	for name, want := range map[string]NamedEpisode{
		"Show.S02E02.On.the.East.Sea.Road.1080p.WEB-JOD":      {Fits: true, Maybe: true, Known: true},
		"Show.S02E07.For.the.Title.of.Strongest.480p.WEB-JOD": {Fits: true, Moved: true, Maybe: true, Known: true},
		"Show.S02E03.Something.Entirely.Else.1080p.WEB-JOD":   {Maybe: true},
		"Show.S02E04.Something.Entirely.Else.1080p.WEB-JOD":   {Maybe: true},
		"Show.S02E05.Something.Entirely.Else.1080p.WEB-JOD":   {Maybe: true},
		"Show.S02E07.Something.Entirely.Else.1080p.WEB-JOD":   {Known: true},
		"Show.S05E01.Something.Entirely.Else.1080p.WEB-JOD":   {},
	} {
		got, ok := EpisodeNamed(releasename.Parse(name, releasename.Hints{Show: true}), eps)
		got.Episode = EpisodeRef{}
		if !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", name, got, ok, want)
		}
	}
	for _, name := range []string{"Show.S02E02.Pilot.1080p.WEB-JOD", "Show.S02E02.1080p.WEB-JOD", "Show.S02.1080p.WEB-JOD"} {
		if got, ok := EpisodeNamed(releasename.Parse(name, releasename.Hints{Show: true}), eps); ok {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
