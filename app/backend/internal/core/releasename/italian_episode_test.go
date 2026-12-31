package releasename

import (
	"slices"
	"testing"
)

// Italian sites write the episode in words: "Stagione 2 Episodio 5".
func TestItalianEpisodeWords(t *testing.T) {
	for _, tc := range []struct {
		name     string
		season   int
		episodes []int
	}{
		{"Holy.Show.Stagione.2.Episodio.5.iTA.720p", 2, []int{5}},
		{"Holy Show - Stagione 2 - Puntata 4 [1080p]", 2, []int{4}},
		{"Holy.Show.stagione_1_episodio_12", 1, []int{12}},
		{"Holy Show Stagione 3 Episodi 1-4 ITA", 3, []int{1, 2, 3, 4}},
		{"Holy Show Stagione 3 Puntate 5-6", 3, []int{5, 6}},
		{"Holy Show Season 3 Episode 1-3 1080p", 3, []int{1, 2, 3}},
		{"Holy Show Stagione 2 Episodio 5v2", 2, []int{5}},
		{"Holy Show Stagione 2 Episodio 5-480p", 2, []int{5}},
		// The whole season stays a season.
		{"Holy.Show.Stagione.2.Completa.iTA.1080p", 2, nil},
		{"Holy Show Stagione 2 1080p", 2, nil},
		// A range written backwards is its first episode only.
		{"Holy Show Stagione 2 Episodio 5-2", 2, []int{5}},
		// A resolution after the number is not the end of a range.
		{"Holy Show Stagione 2 Episodio 5 - 720p", 2, []int{5}},
	} {
		r := Parse(tc.name, Hints{}).Show
		if r == nil || !slices.Equal(r.Seasons, []int{tc.season}) || !slices.Equal(r.Episodes, tc.episodes) {
			t.Errorf("%s: got %+v, want season %d episodes %v", tc.name, r, tc.season, tc.episodes)
		}
	}
	if got := Parse("Holy.Show.Stagione.2.Episodio.5.720p", Hints{}).Title.Value; got != "Holy Show" {
		t.Errorf("title: got %q", got)
	}
}
