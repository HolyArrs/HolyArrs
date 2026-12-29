package sources

import (
	"strings"
	"testing"
)

// A short episode name still tells two shows of one name apart when it is
// exactly the other show's at that number, also against the Source's id.
func TestShortEpisodeNameOfTheOtherShow(t *testing.T) {
	ours := [3]string{"My First Day", "My Mentor in Chief", "My Best Friend's Mistake"}
	theirs := [3]string{"My Return", "My Odds", "He's Back"}
	const s, end = "Copper.Valley.", ".1080p.WEBRip.10bit.EAC3.5.1.x265-iVy"
	for _, c := range []struct {
		name         string
		ours, theirs [3]string
		tvdb         int
		byID         bool
		want         string // "" when it is taken
	}{
		{name: "S01E01.My.Return", ours: ours, theirs: theirs, tvdb: 4242, want: "its episode name is that of S01E01 of Copper Valley (2001)"},
		{name: "S01E01.My.Return", ours: ours, theirs: theirs, byID: true, want: "its episode name is that of S01E01"},
		{name: "S01E02.My.Odds", ours: ours, theirs: theirs, tvdb: 4242, want: "its episode name is that of S01E02"},
		{name: "S01E03.Hes.Back", ours: ours, theirs: theirs, tvdb: 4242, want: "its episode name is that of S01E03"},
		{name: "S01E01.My.First.Day", ours: ours, theirs: theirs, tvdb: 4242},
		{name: "S01E01", ours: ours, theirs: theirs, tvdb: 4242},              // no name
		{name: "S01E01.Other.Words", ours: ours, theirs: theirs, tvdb: 4242},  // neither show's
		{name: "S01E01.My.Odds", ours: ours, theirs: theirs, tvdb: 4242},      // the other's, at another number
		{name: "S01E01E02.My.Return", ours: ours, theirs: theirs, tvdb: 4242}, // two episodes
		{name: "S01", ours: ours, theirs: theirs, tvdb: 4242},
		{name: "S01E01.My.Return", ours: [3]string{"My Return", ours[1], ours[2]}, theirs: theirs, tvdb: 4242},          // both have it
		{name: "S01E01.My.Return", ours: [3]string{ours[0], "My Return", ours[2]}, theirs: theirs, tvdb: 4242},          // ours, numbered otherwise
		{name: "S01E01.My.Return", ours: [3]string{"My Return: Day One", ours[1], ours[2]}, theirs: theirs, tvdb: 4242}, // the start of ours
		{name: "S01E01.My.Return", ours: [3]string{"TBA", ours[1], ours[2]}, theirs: theirs, tvdb: 4242},                // ours is not known yet
		{name: "S01E01.Pilot", ours: ours, theirs: [3]string{"Pilot", theirs[1], theirs[2]}, tvdb: 4242},                // too common a word
		{name: "S01E01.FINALE", ours: ours, theirs: [3]string{"Finale", theirs[1], theirs[2]}, tvdb: 4242},              // said of the file
		{name: "S01E01.Reunion", ours: ours, theirs: [3]string{"Reunion", theirs[1], theirs[2]}, tvdb: 4242},            // one word
		{name: "S01E01.PROPER", ours: ours, theirs: [3]string{"Proper", theirs[1], theirs[2]}, tvdb: 4242},              // a tag
		{name: "S01E01.REPACK", ours: ours, theirs: [3]string{"Repack", theirs[1], theirs[2]}, tvdb: 4242},              // a tag
		{name: "S01E01.GERMAN.DL", ours: ours, theirs: [3]string{"German", theirs[1], theirs[2]}, tvdb: 4242},           // a language
		{name: "2015.S01E01.My.Return", ours: ours, theirs: theirs},                                                     // the year is ours
	} {
		f, sr, set := twoShows(t, c.ours, c.theirs)
		exec(t, f.fixture, "UPDATE titles SET status = 'running' WHERE year = 2001")
		got := doubtOf(t, sr, set, found{item: Item{Title: s + c.name + end, TVDB: c.tvdb}, byID: c.byID})
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s with ours %q, id %d: %q, want %q", c.name, c.ours[0], c.tvdb, got, c.want)
		}
	}
}
