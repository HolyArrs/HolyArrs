package mediafiles

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// h264_4k matches a 2160p name whose video is H.264, and nothing else.
func TestH264FourKTrait(t *testing.T) {
	cases := map[string]bool{
		"One Piece EP1168 Ancient History The Harley Passed Down by Elbaph 2160p BILI WEB-DL JPN AAC2 0 H 264 MSubs-ToonsHub": true,
		"[ToonsHub] BLEACH Thousand-Year Blood War - S17E17 (JAP 2160p x264 AAC) [Multi-Subs]":                                true,
		"The.Odyssey.2026.2160p.SDR.AVC.IMAX.BluRay.DTS-HD.MA.5.1-KAY.mkv":                                                    true,
		"One Piece EP1168 Ancient History The Harley Passed Down by Elbaph 1080p BILI WEB-DL JPN AAC2 0 H 264 MSubs-ToonsHub": false,
		"The.Lantern.Keepers.2021.2160p.WEB-DL.DDP5.1.H.265-QUILL":                                                            false,
		"The.Lantern.Keepers.2021.2160p.WEB-DL.DV.HDR.x265-QUILL":                                                             false,
		"The.Lantern.Keepers.2021.2160p.WEB-DL.AV1-QUILL":                                                                     false,
		// no codec named: nothing to say
		"Click (2006) 2160p 4K BluRay 5 1-LAMA": false,
	}
	for name, want := range cases {
		if got, _ := traitMatches("h264_4k", releasename.Parse(name, releasename.Hints{})); got != want {
			t.Errorf("%s: h264_4k = %v, want %v", name, got, want)
		}
	}
}

// The ready-made 4K and Best sets mark down 4K that is H.264, so a 1080p
// source scaled up to 2160p (an anime web release at 1.3 GB an episode)
// stays under the points a set needs.
func TestFourKMarksDownH264FourK(t *testing.T) {
	fake := releasename.Parse("One Piece EP1168 Ancient History The Harley Passed Down by Elbaph 2160p BILI WEB-DL JPN AAC2 0 H 264 MSubs-ToonsHub", releasename.Hints{})
	real := releasename.Parse("The.Lantern.Keepers.2021.2160p.WEB-DL.DV.HDR.DDP5.1.H.265-QUILL", releasename.Hints{})
	for _, rules := range []PickRulesBody{FourK(), Best()} {
		if !slices.ContainsFunc(rules.Traits, func(tp TraitPoints) bool { return tp.Trait == "h264_4k" && tp.Points < 0 }) {
			t.Fatalf("the preset has no h264_4k penalty: %+v", rules.Traits)
		}
		if got := sumPoints(fake, rules); got >= rules.MinPoints {
			t.Errorf("H.264 4K scores %d, needs to stay under %d", got, rules.MinPoints)
		}
		if got := sumPoints(real, rules); got < rules.MinPoints {
			t.Errorf("HEVC 4K scores %d, below %d", got, rules.MinPoints)
		}
	}
}

// A profile can refuse H.264 4K outright by listing the trait under Never.
func TestH264FourKInNever(t *testing.T) {
	rules := FourK()
	rules.Never = append(rules.Never, "h264_4k")
	if err := CheckPickRules("Mine", []string{"show"}, rules); err != nil {
		t.Fatalf("h264_4k is not a trait Pick rules take: %v", err)
	}
}
