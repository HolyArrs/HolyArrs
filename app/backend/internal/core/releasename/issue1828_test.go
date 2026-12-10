package releasename

import "testing"

// #1828: Spanish site files put tag brackets between the title and
// "[Cap.SEE]"; the title must stop before them, numbers in it or not.
func TestIssue1828CapEpisodeTitle(t *testing.T) {
	cases := []struct {
		name, title string
		season, ep  int
	}{
		{"Los testamentos [HDTV 720p][Cap.101].mkv", "Los testamentos", 1, 1},
		{"Los testamentos [HDTV 720p][Cap.110].mkv", "Los testamentos", 1, 10},
		{"Los testamentos [HDTV][Cap.1001].mkv", "Los testamentos", 10, 1},
		{"9-1-1 [HDTV 720p][Cap.101].mkv", "9-1-1", 1, 1},
		{"Los 100 [HDTV 720p][Cap.203].mkv", "Los 100", 2, 3},
		{"24 [HDTV][AC3 5.1 Castellano][Cap.801].mkv", "24", 8, 1},
		// Cases that must not change.
		{"Los testamentos [Cap.110].mkv", "Los testamentos", 1, 10},
		{"Los.testamentos.S01E10.HDTV.720p720P.SPANISH", "Los testamentos", 1, 10},
		{"Show Name S02E03 [1080p].mkv", "Show Name", 2, 3},
	}
	for _, c := range cases {
		for _, show := range []bool{false, true} {
			r := Parse(c.name, Hints{Show: show})
			if r.Show == nil || r.Title.Value != c.title || len(r.Show.Seasons) != 1 || r.Show.Seasons[0] != c.season || len(r.Show.Episodes) != 1 || r.Show.Episodes[0] != c.ep {
				t.Errorf("%q (show=%v): title %q, numbers %+v; want %q S%02dE%02d", c.name, show, r.Title.Value, r.Show, c.title, c.season, c.ep)
			}
		}
	}
	// A leading [group] stays the group, not a cut title.
	if r := Parse("[SubsPlease] Frieren - 05 (1080p) [ABCD1234].mkv", Hints{}); r.Title.Value != "Frieren" {
		t.Errorf("anime title %q", r.Title.Value)
	}
}
