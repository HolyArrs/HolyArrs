package library

import (
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func oldHalf(day, title string, season, number int) OldEpisode {
	return OldEpisode{Season: season, Number: number, AirDate: day, Title: title}
}

// An old app lists the halves of an episode as episodes of their own, marked
// "(1)" and "(2)"; the details source here has the one episode.
func TestSameEpisodeIgnoresPartMarks(t *testing.T) {
	eps := []mediafiles.Item{hereEp(1, "2007-10-11", "Launch Party"), hereEp(2, "2007-10-18", "Money (Part 1)")}
	idx := indexEpisodes(eps)
	for _, c := range []struct {
		old  OldEpisode
		want int64
	}{
		{oldHalf("2007-10-11", "Launch Party (1)", 4, 5), 1},
		{oldHalf("2007-10-11", "Launch Party (2)", 4, 6), 1},
		{oldHalf("2007-10-11", "Launch Party, Part Two", 4, 6), 1},
		{oldHalf("2007-10-18", "Money", 4, 7), 2},
		{oldHalf("2007-10-18", "Money (2)", 4, 8), 2},
		{oldHalf("2007-10-18", "Launch Party (1)", 4, 5), 0}, // another day
	} {
		if got := sameEpisode(c.old, idx, map[string]int{}); got != c.want {
			t.Errorf("%q on %s: got %d, want %d", c.old.Title, c.old.AirDate, got, c.want)
		}
	}
}

// The Office shape: Sonarr has a file for each half, here the show has one
// episode, and an earlier import put the files on episodes by their numbers.
// The first half of each takes its episode and the second half waits.
func TestPlanOldEpisodesHalvesOfOneEpisode(t *testing.T) {
	eps := []mediafiles.Item{
		hereEp(1, "2007-09-27", "Fun Run"),
		hereEp(2, "2007-10-04", "Dunder Mifflin Infinity"),
		hereEp(3, "2007-10-11", "Launch Party"),
		hereEp(4, "2008-05-15", "Goodbye Toby"),
	}
	old := map[string][]OldEpisode{
		"fun1.mkv":  {oldHalf("2007-09-27", "Fun Run (1)", 4, 1)},
		"fun2.mkv":  {oldHalf("2007-09-27", "Fun Run (2)", 4, 2)},
		"dmi1.mkv":  {oldHalf("2007-10-04", "Dunder Mifflin Infinity (1)", 4, 3)},
		"dmi2.mkv":  {oldHalf("2007-10-04", "Dunder Mifflin Infinity (2)", 4, 4)},
		"lp1.mkv":   {oldHalf("2007-10-11", "Launch Party (1)", 4, 5)},
		"lp2.mkv":   {oldHalf("2007-10-11", "Launch Party (2)", 4, 6)},
		"toby1.mkv": {oldHalf("2008-05-15", "Goodbye, Toby (1)", 4, 18)},
		"toby2.mkv": {oldHalf("2008-05-15", "Goodbye, Toby (2)", 4, 19)},
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var files []mediafiles.File
	for i, n := range []string{"fun1", "fun2", "dmi1", "dmi2", "lp1", "lp2", "toby1", "toby2"} {
		f := mediafiles.File{ID: int64(i + 1), RelativePath: "Season 4/" + n + ".mkv", Origin: "adopted", CreatedAt: at, UpdatedAt: at}
		files = append(files, f)
	}
	// Numbers put fun1 on Fun Run, fun2 on DMI, dmi1 on Launch Party, dmi2
	// nowhere; lp and toby halves wait.
	held := map[int64][]int64{1: {1}, 2: {2}, 3: {3}}
	files[3].Origin, files[4].Origin, files[5].Origin, files[6].Origin, files[7].Origin = "found", "found", "found", "found", "found"
	want, free := planOldEpisodes(files, old, eps, held, false)
	got := map[int64]int64{}
	for _, w := range want {
		got[w.FileID] = w.EpisodeIDs[0]
	}
	if !slices.Equal(free, []int64{2, 3}) && !slices.Equal(free, []int64{3, 2}) {
		t.Errorf("freed %v, want the files on another episode's place (2 and 3)", free)
	}
	wantPlaced := map[int64]int64{3: 2, 5: 3, 7: 4} // dmi1, lp1, toby1
	if len(got) != len(wantPlaced) {
		t.Fatalf("placed %v, want %v", got, wantPlaced)
	}
	for f, e := range wantPlaced {
		if got[f] != e {
			t.Errorf("file %d placed on %d, want %d (all: %v)", f, got[f], e, got)
		}
	}
}

// Once the first halves hold their episodes, planning again changes nothing.
func TestPlanOldEpisodesHalvesAgain(t *testing.T) {
	eps := []mediafiles.Item{hereEp(1, "2007-10-11", "Launch Party")}
	old := map[string][]OldEpisode{
		"lp1.mkv": {oldHalf("2007-10-11", "Launch Party (1)", 4, 5)},
		"lp2.mkv": {oldHalf("2007-10-11", "Launch Party (2)", 4, 6)},
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	files := []mediafiles.File{
		{ID: 1, RelativePath: "s/lp1.mkv", Origin: "adopted", CreatedAt: at, UpdatedAt: at},
		{ID: 2, RelativePath: "s/lp2.mkv", Origin: "found", CreatedAt: at, UpdatedAt: at},
	}
	want, free := planOldEpisodes(files, old, eps, map[int64][]int64{1: {1}}, false)
	if len(want) != 0 || len(free) != 0 {
		t.Errorf("want %v, free %v", want, free)
	}
}

// Files of one name on one day that are not marked as halves are not told
// apart, and neither is a half-marked file with a whole one.
func TestPlanOldEpisodesNotHalves(t *testing.T) {
	eps := []mediafiles.Item{hereEp(1, "2020-01-22", "Delta")}
	files := []mediafiles.File{{ID: 1, RelativePath: "s/a.mkv"}, {ID: 2, RelativePath: "s/b.mkv"}}
	for name, old := range map[string]map[string][]OldEpisode{
		"unmarked":  {"a.mkv": {oldHalf("2020-01-22", "Delta", 1, 1)}, "b.mkv": {oldHalf("2020-01-22", "Delta", 1, 2)}},
		"one whole": {"a.mkv": {oldHalf("2020-01-22", "Delta (1)", 1, 1)}, "b.mkv": {oldHalf("2020-01-22", "Delta", 1, 2)}},
		"same part": {"a.mkv": {oldHalf("2020-01-22", "Delta (1)", 1, 1)}, "b.mkv": {oldHalf("2020-01-22", "Delta (1)", 1, 1)}},
	} {
		if want, free := planOldEpisodes(files, old, eps, nil, false); len(want) != 0 || len(free) != 0 {
			t.Errorf("%s: want %v, free %v", name, want, free)
		}
	}
}

// A double-length file the old app lists as two episodes is the one episode
// here. A file on a special of the same name and day is on it too.
func TestPlanOldEpisodesDoubleLengthAndSpecial(t *testing.T) {
	special := numbered(2, 0, 19, "2010-06-20", "Partial Terms of Endearment")
	eps := []mediafiles.Item{hereEp(1, "2011-05-19", "Search Committee"), special}
	old := map[string][]OldEpisode{
		"sc.mkv": {oldHalf("2011-05-19", "Search Committee (1)", 7, 25), oldHalf("2011-05-19", "Search Committee (2)", 7, 26)},
		"fg.mkv": {oldHalf("2010-06-20", "Partial Terms of Endearment", 8, 21)},
	}
	files := []mediafiles.File{{ID: 1, RelativePath: "s/sc.mkv"}, {ID: 2, RelativePath: "s/fg.mkv"}}
	want, free := planOldEpisodes(files, old, eps, nil, false)
	if len(free) != 0 || len(want) != 2 || want[0].EpisodeIDs[0] != 1 || len(want[0].EpisodeIDs) != 1 || want[1].EpisodeIDs[0] != 2 {
		t.Errorf("want %+v, free %v", want, free)
	}
	// Placed, planning again leaves them.
	if want, free := planOldEpisodes(files, old, eps, map[int64][]int64{1: {1}, 2: {2}}, false); len(want) != 0 || len(free) != 0 {
		t.Errorf("again: want %v, free %v", want, free)
	}
}
