package shows

import "testing"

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
