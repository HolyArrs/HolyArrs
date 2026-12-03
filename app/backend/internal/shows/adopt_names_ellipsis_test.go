package shows

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestSameCutNames(t *testing.T) {
	cases := []struct {
		file, ep string
		want     bool
	}{
		{"Until We Meet Again…", "Until We Meet Again...", true},
		{"Until We Meet Again...", "Until We Meet Again…", true},
		{"Until We Meet Again...", "Until We Meet Again...", true},
		{"Until We Meet Again…", "Until We Meet Again", false},
		{"Until We Meet...", "Until We Meet Again...", false},
		{"Until We Meet...", "Until We Meet Again", false},
		{"Until We Meet Again", "Until We Meet Again...", true},
		{"Reunion", "Reunion", true},
	}
	for _, c := range cases {
		if got := formOf(c.file).same(formOf(c.ep)); got != c.want {
			t.Errorf("same(%q, %q) = %v, want %v", c.file, c.ep, got, c.want)
		}
	}
}

// A file whose episode name ends in an ellipsis is placed by name when the
// episode name ends in one too (#1255); a prefix-only name is not.
func TestByTitleCutNames(t *testing.T) {
	x := newEpisodeIndex(metadata.Show{Episodes: []metadata.Episode{
		{Season: 1, Number: 63, Name: "The Return of Goku"},
		{Season: 1, Number: 64, Name: "Until We Meet Again..."},
	}})
	for _, c := range []struct {
		file string
		want []int
	}{
		{"Until We Meet Again…", []int{1}},
		{"Until We Meet Again...", []int{1}},
		{"Until We Meet...", nil},
		{"The Return of Goku", []int{0}},
	} {
		got, _ := x.byTitle(namesOf(c.file), 1)
		if !slices.Equal(got, c.want) {
			t.Errorf("byTitle(%q) = %v, want %v", c.file, got, c.want)
		}
	}
}
