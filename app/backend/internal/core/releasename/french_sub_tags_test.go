package releasename

import "testing"

// French subtitle tags (VOSTFR, SUBFRENCH, ...) mark a release as carrying
// French subtitles; "Multi Subs" (every track, English included) clears them.
func TestFrenchSubtitleTags(t *testing.T) {
	for name, want := range map[string]bool{
		"Show Name The Movie (2025) SUBFRENCH 1080p CR WEB-DL AAC2.0 x264-GRP (VOSTFR, Multi Subs, Multi Audio...)": false, // CR rip: every subtitle track, English included
		"Show Name - Integrale (2007) FANSUB VOSTFR 1080p 10bits BluRay x265 AAC -GRP":                              true,
		"Show Name S04 VOSTFR 1080p WEB x264 E-AC-3 -GRP (MAX)":                                                     true,
		"Movie.Title.2019.SUBFR.1080p.WEB.H264-GRP":                                                                 true,
		"Movie.Title.2019.FRENCH.SUBS.1080p.WEB.H264-GRP":                                                           true,
		"Movie Title (2019) 1080p WEB-DL x264 (Multi Subs)-GRP":                                                     false,
		"Movie.Title.2019.1080p.WEB.H264.English.Subs-GRP":                                                          false,
		"Movie.Title.2019.FRENCH.1080p.WEB.H264-GRP":                                                                false,
	} {
		r := Parse(name, Hints{})
		if got := r.Has("hardcoded_subs"); got != want {
			t.Errorf("%q: hardcoded_subs %v, want %v", name, got, want)
		}
		if want && len(r.Languages) != 0 {
			t.Errorf("%q: languages %v, want none", name, r.Languages)
		}
	}
}
