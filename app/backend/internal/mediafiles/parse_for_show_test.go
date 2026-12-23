package mediafiles

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

func TestParseForShow(t *testing.T) {
	eps := []EpisodeRef{{ItemID: 1, Season: 1, Episode: 5, Absolute: 5}, {ItemID: 2, Season: 2, Episode: 3, Absolute: 15}, {ItemID: 3, Season: 2, Episode: 4, Absolute: 16}, {ItemID: 4, Season: 1, Episode: 3, Absolute: 3}}
	names := map[int]string{2: "Rising"}
	for _, tc := range []struct {
		name, file string
		aliases    []string
		others     []TitleRef
		seasons    []int
		episodes   []int
		absolute   []int
		fix        int
	}{
		{"season name", "Some Show Rising - 03 1080p", nil, nil, []int{2}, []int{3}, nil, 0},
		{"season name with a version", "Some Show Rising - 03v2 1080p", nil, nil, []int{2}, []int{3}, nil, 1},
		{"range with a version (which a range never keeps)", "Some Show Rising 03-04v2 1080p", nil, nil, []int{2}, []int{3, 4}, nil, 0},
		{"season name that is an alias too", "Some Show Rising - 03 1080p", []string{"Some Show Rising"}, nil, []int{2}, []int{3}, nil, 0},
		{"the season has no such episode", "Some Show Rising - 15 1080p", []string{"Some Show Rising"}, nil, nil, nil, []int{15}, 0},
		{"its own season number stands", "Some Show Rising S01E05 1080p", []string{"Some Show Rising"}, nil, []int{1}, []int{5}, nil, 0},
		{"its own season number has no such episode", "Some Show Rising S01E04 1080p", []string{"Some Show Rising"}, nil, []int{2}, []int{4}, nil, 0},
		{"another show has that name", "Some Show Rising - 03 1080p", nil, []TitleRef{{ID: 9, Name: "Some Show Rising", Kind: "show"}}, nil, nil, []int{3}, 0},
		{"plain name", "Some Show S01E05 1080p", nil, nil, []int{1}, []int{5}, nil, 0},
	} {
		show := TitleRef{ID: 1, Name: "Some Show", Aliases: tc.aliases, SeasonNames: names}
		p := ParseForShow(tc.file, releasename.Hints{}, show, tc.others, OrderAired, eps)
		if p.Show == nil || !slices.Equal(p.Show.Seasons, tc.seasons) || !slices.Equal(p.Show.Episodes, tc.episodes) || !slices.Equal(p.Show.Absolute, tc.absolute) || p.Fix != tc.fix {
			t.Errorf("%s: %q read %+v fix %d", tc.name, tc.file, p.Show, p.Fix)
		}
	}
}
