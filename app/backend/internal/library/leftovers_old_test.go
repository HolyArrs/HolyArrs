package library

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func oldEp(day, title string) OldEpisode { return OldEpisode{AirDate: day, Title: title} }

func hereEp(id int64, day, name string) mediafiles.Item {
	return mediafiles.Item{ID: id, AirDay: &day, Name: &name}
}

// An old episode is one here only when its air day and name leave no doubt.
func TestSameEpisode(t *testing.T) {
	eps := []mediafiles.Item{
		hereEp(1, "2020-01-01", "Pilot"),
		hereEp(2, "2020-01-08", "The Long Night"),
		hereEp(3, "2020-01-15", "Episode 3"),
		hereEp(4, "2021-01-01", "Reunion"),
		hereEp(5, "2022-01-01", "Reunion"),
		hereEp(6, "2023-05-05", "Twice"),
		hereEp(7, "2023-05-05", "Twice"),
	}
	cases := []struct {
		name string
		old  OldEpisode
		want int64
		seen int // old episodes with this name, 1 when 0
	}{
		{name: "same day and name", old: oldEp("2020-01-08", "The long night!"), want: 2},
		{name: "a day apart, one such name", old: oldEp("2020-01-09", "The Long Night"), want: 2},
		{name: "two days apart", old: oldEp("2020-01-10", "The Long Night")},
		{name: "a day apart, name only counts", old: oldEp("2020-01-16", "Episode 3")},
		{name: "same day, name only counts", old: oldEp("2020-01-15", "Episode 3"), want: 3},
		{name: "a day apart, name twice in the old list", old: oldEp("2020-01-09", "The Long Night"), seen: 2},
		{name: "same day, another name", old: oldEp("2020-01-08", "Something Else")},
		{name: "name in two seasons, day picks", old: oldEp("2022-01-01", "Reunion"), want: 5},
		{name: "name in two seasons, day off", old: oldEp("2022-01-02", "Reunion")},
		{name: "two episodes fit", old: oldEp("2023-05-05", "Twice")},
		{name: "no day", old: oldEp("", "Pilot")},
		{name: "no name", old: oldEp("2020-01-01", "")},
	}
	for _, c := range cases {
		names := map[string]int{plainName(c.old.Title): max(c.seen, 1)}
		if got := sameEpisode(c.old, eps, names); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// On a fresh import a file on the wrong episode moves or is let go; on a
// show already here only waiting files are placed.
func TestPlanOldEpisodes(t *testing.T) {
	eps := []mediafiles.Item{
		hereEp(1, "2020-01-01", "Alpha"),
		hereEp(2, "2020-01-08", "Bravo"),
		hereEp(3, "2020-01-15", "Charlie"),
		hereEp(4, "2020-01-22", "Delta"),
	}
	waiting := func(id int64, path string) mediafiles.File { return mediafiles.File{ID: id, RelativePath: path} }
	old := map[string][]OldEpisode{
		"moved.mkv":     {oldEp("2020-01-08", "Bravo")},   // sits on Alpha
		"wrong.mkv":     {oldEp("2019-03-01", "Unknown")}, // sits on Charlie, matches nothing
		"right.mkv":     {oldEp("2020-01-01", "Alpha")},   // waits; Alpha is freed
		"twin-a.mkv":    {oldEp("2020-01-22", "Delta")},
		"twin-b.mkv":    {oldEp("2020-01-22", "Delta")},
		"half.mkv":      {oldEp("2020-01-15", "Charlie"), oldEp("2019-01-01", "Nope")},
		"dismissed.mkv": {oldEp("2020-01-15", "Charlie")},
	}
	dismissed := waiting(7, "dismissed.mkv")
	dismissed.LeftoverDismissed = true
	files := []mediafiles.File{
		waiting(1, "s/moved.mkv"), waiting(2, "s/wrong.mkv"), waiting(3, "s/right.mkv"),
		waiting(4, "s/twin-a.mkv"), waiting(5, "s/twin-b.mkv"), waiting(6, "s/half.mkv"), dismissed,
		waiting(8, "s/untracked.mkv"),
	}
	held := map[int64][]int64{1: {1}, 2: {3}, 8: {2}} // untracked is in the way of moved
	placed := func(ms []LeftoverMatch) (out []int64) {
		for _, m := range ms {
			out = append(out, m.FileID, m.EpisodeIDs[0])
		}
		return out
	}
	want, free := planOldEpisodes(files, old, eps, held, true)
	if got := placed(want); !slices.Equal(got, []int64{1, 2, 3, 1}) {
		t.Errorf("fresh placed = %v", got)
	}
	if !slices.Equal(free, []int64{1, 2, 8}) {
		t.Errorf("fresh freed = %v", free)
	}
	want, free = planOldEpisodes(files, old, eps, held, false)
	if got := placed(want); !slices.Equal(got, []int64{3, 1}) || free != nil {
		t.Errorf("again placed = %v, freed = %v", got, free)
	}
}
