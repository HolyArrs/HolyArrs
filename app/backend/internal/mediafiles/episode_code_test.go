package mediafiles

import "testing"

func TestEpisodeCode(t *testing.T) {
	parked := -9
	if n := (Numbers{Episode: &parked}); !n.Unnumbered() || (Numbers{}).Unnumbered() {
		t.Error("only an episode under a negative number has none")
	}
	for want, n := range map[string][2]int{"S04E07": {4, 7}, "S04": {4, parked}, "S01E100": {1, 100}} {
		if got := EpisodeCode(n[0], n[1]); got != want {
			t.Errorf("%v: %s, want %s", n, got, want)
		}
	}
}
