package sources

import (
	"net/url"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	groupPack    = "[RUbaDUB] Copper Valley (Complete) (WEB 1080p x264) (Dual Audio)"
	completePack = "Copper.Valley.Complete.Series.1080p.WEB-DL.H.264-QUILL"
)

// oneSeason leaves the fixture show with its first season only.
func oneSeason(t *testing.T, f showFix) {
	t.Helper()
	for _, q := range []string{"DELETE FROM slots WHERE item_id IN (SELECT id FROM items WHERE part_id = ?)", "DELETE FROM items WHERE part_id = ?", "DELETE FROM parts WHERE id = ?"} {
		exec(t, f.fixture, q, f.parts[2])
	}
}

// With the settings as they come, a pack that gives no season is taken like a
// season pack for a show of one season, and not for a show of two.
func TestSearchTakesAWholeShowOfOneSeason(t *testing.T) {
	for _, c := range []struct {
		name  string
		prep  func(showFix)
		taken bool
		code  string
	}{
		{groupPack, func(f showFix) { oneSeason(t, f) }, true, ""},
		{completePack, func(f showFix) { oneSeason(t, f) }, true, ""},
		{groupPack, nil, false, "match.episode"},
		{completePack, nil, false, "match.several_seasons"},
		{groupPack, func(f showFix) {
			oneSeason(t, f)
			exec(t, f.fixture, "UPDATE titles SET name = 'Copper Valley', year = 1987 WHERE kind = 'movie'")
		}, false, "match.namesake"},
	} {
		ts := &tvServer{answer: func(url.Values) []string { return []string{c.name + "|3600"} }}
		f := seedShow(t, ts.start(t), nil)
		if c.prep != nil {
			c.prep(f)
		}
		runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f.parts[1]}, map[string]any{"version_id": f.verID})
		rel := relByName(t, f.fixture, c.name)
		if taken := rel.State == "chosen" && len(PickSlots(rel)) == 3; taken != c.taken || c.code != "" && !hasCode(rel, c.code) {
			t.Errorf("%s: %s %v %v, want taken %v %s", c.name, rel.State, PickSlots(rel), reasonCodes(rel), c.taken, c.code)
		}
	}
}

func TestSearchTakesAWholeShowAFewEpisodesAtATime(t *testing.T) {
	for _, one := range []bool{true, false} {
		ts := &tvServer{answer: func(url.Values) []string { return []string{groupPack + "|3600"} }}
		f := seedShow(t, ts.start(t), nil)
		packWindowShow(t, f)
		if one {
			oneSeason(t, f)
		}
		runKind(t, f.fixture, &Searcher{Store: f.s, PackReady: ready(true)}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E01"]}, nil)
		rel := relByName(t, f.fixture, groupPack)
		if taken := rel.State == "chosen" && slices.Equal(PickSlots(rel), []int64{f.slots["S01E01"], f.slots["S01E02"]}); taken != one {
			t.Errorf("one season %v: %s %v %v", one, rel.State, PickSlots(rel), reasonCodes(rel))
		}
	}
}

// A feed is read against the whole Library.
func TestFeedMatchesAWholeShow(t *testing.T) {
	show := mediafiles.TitleRef{ID: 1, Name: "Copper Valley", Kind: "show"}
	movie := mediafiles.TitleRef{ID: 2, Name: "Copper Valley", Year: 1987, Kind: "movie"}
	if m := matchFeedItem(Item{Title: groupPack}, []mediafiles.TitleRef{show}, true, false); m.Title == nil || m.Title.ID != 1 {
		t.Errorf("show: %+v", m)
	}
	if m := matchFeedItem(Item{Title: groupPack}, []mediafiles.TitleRef{show, movie}, true, false); m.Title != nil && m.Title.ID == 1 {
		t.Errorf("a movie has the name too: %+v", m)
	}
}
