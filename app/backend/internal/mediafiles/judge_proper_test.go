package mediafiles

import (
	"slices"
	"testing"
)

// A fixed copy from another group does not repair the file in the Library,
// so it may not replace it with fewer points (#1935).
func TestTakeAnyFixFromAnotherGroupKeepsPoints(t *testing.T) {
	rules := GoodEveryday()
	const proper = "The.Lantern.Keepers.2021.PROPER.1080p.WEB-DL.H.265-QUILL"
	pts := sumPoints(release(row{Name: proper}).Parse, rules)
	for _, tc := range []struct {
		name  string
		group string
		cur   int
		want  bool
	}{
		{"same group, fewer points", "QUILL", pts + 1000, true},
		{"same group, other case", "quill", pts + 1000, true},
		{"other group, fewer points", "TINCAN", pts + 1000, false},
		{"other group, one point fewer", "TINCAN", pts + 1, false},
		{"other group, equal points", "TINCAN", pts, true},
		{"other group, more points", "TINCAN", pts - 5, true},
		{"file without a group, fewer points", "", pts + 1000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := release(row{Name: proper})
			cur := &Current{Step: "1080p_web", Points: tc.cur, Group: tc.group}
			v := Judge(rel, setFor(t, rel, cur), rules)
			if got := slices.Contains(codes(v, "pass"), "better.fix"); got != tc.want {
				t.Fatalf("better.fix = %v, want %v: %+v", got, tc.want, v.Reasons)
			}
		})
	}
}
