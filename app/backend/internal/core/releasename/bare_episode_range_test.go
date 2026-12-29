package releasename

import (
	"slices"
	"testing"
)

func seq(a, b int) []int {
	out := make([]int, 0, b-a+1)
	for i := a; i <= b; i++ {
		out = append(out, i)
	}
	return out
}

func TestBareEpisodeRange(t *testing.T) {
	want16 := seq(1, 16)
	cases := []struct {
		name  string
		fix   int
		group string
	}{
		{"Some.Drama.E01-E16.1080p.WEB-DL-X", 0, "X"},
		{"Some.Drama.E01-16.1080p.WEB-DL-X", 0, "X"},
		{"Some Drama E01-16.END 1080p-X", 0, "X"},
		{"Some.Drama.E01~E16.1080p-X", 0, "X"},
		{"Some.Drama.EP01-EP16.1080p-X", 0, "X"},
		{"Some.Drama.EP01-16.1080p-X", 0, "X"},
		{"Some.Drama.E01-EP16.1080p-X", 0, "X"},
		{"Some.Drama.E01.to.E16.1080p-X", 0, "X"},
		{"Some.Drama.E01-E16END.1080p-X", 0, "X"},
		{"Some.Drama.E01v2-E16v2.1080p-X", 1, "X"},
		{"Some.Drama.E01–E16.1080p-X", 0, "X"},
		// Groupless endings must not strip the trailing episode number as a group.
		{"Some.Drama.E01-16", 0, ""},
		{"Some.Drama.E01-E16", 0, ""},
		{"Some.Drama.E01-EP16", 0, ""},
		{"Some.Drama.E01-E16END", 0, ""},
		{"Some.Drama.E01v2-E16v2", 1, ""},
	}
	for _, tc := range cases {
		r := Parse(tc.name, Hints{Show: true})
		if r.Kind.Value != KindMultiEpisode {
			t.Errorf("%s: kind = %q, want %q", tc.name, r.Kind.Value, KindMultiEpisode)
		}
		if r.Show == nil || !slices.Equal(r.Show.Seasons, []int{1}) || !slices.Equal(r.Show.Episodes, want16) {
			t.Errorf("%s: show = %+v, want season [1] episodes 1..16", tc.name, r.Show)
		}
		if r.Fix != tc.fix {
			t.Errorf("%s: fix = %d, want %d", tc.name, r.Fix, tc.fix)
		}
		if r.Group.Value != tc.group {
			t.Errorf("%s: group = %q, want %q", tc.name, r.Group.Value, tc.group)
		}
	}
}

func TestBareEpisodeSingleAndNegatives(t *testing.T) {
	cases := []struct {
		name string
		ep   int
	}{
		{"Some.Drama.E01.1080p.WEB-DL-X", 1},
		{"Some.Drama.E01-NEXT.1080p-X", 1},
		{"Some.Drama.E01-1080p-X", 1},
		{"Some.Drama.E01-3.Days.1080p-X", 1},
		{"Some.Drama.E01-5.1.1080p-X", 1},
		{"Some.Drama.E01-2026.1080p-X", 1},
		{"Some.Drama.E05-E02.1080p-X", 5},
		{"Some.Drama.E01-E999.1080p-X", 1},
	}
	for _, tc := range cases {
		r := Parse(tc.name, Hints{Show: true})
		if r.Kind.Value != KindEpisode {
			t.Errorf("%s: kind = %q, want %q", tc.name, r.Kind.Value, KindEpisode)
		}
		if r.Show == nil || !slices.Equal(r.Show.Seasons, []int{1}) || !slices.Equal(r.Show.Episodes, []int{tc.ep}) {
			t.Errorf("%s: show = %+v, want season [1] episode [%d]", tc.name, r.Show, tc.ep)
		}
	}
	// Spaced " - 3 Days" is matched earlier by reAbsolute as a single number, never as a range.
	for _, name := range []string{"Some.Drama.E12 - 3 Days-X", "Some.Drama.E01 - 3 Days-X"} {
		r := Parse(name, Hints{Show: true})
		if r.Kind.Value == KindMultiEpisode || r.Show == nil || len(r.Show.Episodes) > 1 || len(r.Show.Absolute) > 1 {
			t.Errorf("%s: parsed as range: kind=%q show=%+v", name, r.Kind.Value, r.Show)
		}
	}
}

func TestBareEpisodeRangeAnimeAndNonShow(t *testing.T) {
	want16 := seq(1, 16)
	for _, name := range []string{
		"[Group] Show E01-E16 [1080p]",
		"[Group] Show E01-16 [1080p]",
	} {
		r := Parse(name, Hints{Show: true})
		if r.Kind.Value != KindAbsolute || r.Show == nil || !slices.Equal(r.Show.Absolute, want16) {
			t.Errorf("%s: got kind=%q show=%+v, want absolute 1..16", name, r.Kind.Value, r.Show)
		}
	}
	r := Parse("Some.Drama.E01-E16.1080p-X", Hints{})
	if r.Kind.Value != "movie" {
		t.Errorf("non-show mode: kind = %q, want movie", r.Kind.Value)
	}
}
