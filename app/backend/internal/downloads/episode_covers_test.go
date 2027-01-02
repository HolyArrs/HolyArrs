package downloads

import "testing"

// Episodes with no number never make a run of numbers.
func TestCoversWithoutNumbers(t *testing.T) {
	eps := []EpisodeLine{{Season: 4, Episode: -10}, {Season: 4, Episode: -9}}
	for i := range eps {
		labelLine(&eps[i], "episode")
	}
	if got := Covers(eps); got != "S04, S04 (2 episodes)" {
		t.Fatal(got)
	}
}
