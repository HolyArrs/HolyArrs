package releasename

import "testing"

// Russian trackers write the codec and the resolution as one word,
// "[H.265/2160p]", and put " / " before the season (#3184).
func TestIssue3184CodecResolutionPair(t *testing.T) {
	for _, c := range []struct {
		name, title, codec string
		res                int
		show               bool
	}{
		{"Король Талсы / Tulsa King  / S4E1-5 of 10 (2026) WEB-DL [H.265/2160p] [4K, SDR, 10-bit]  HDRezka, Lostfilm, TVShows (обновляемая)", "Король Талсы / Tulsa King", "h265", 2160, true},
		{"Гангстерленд / MobLand  / S2E1-10 of 10 (2026) WEB-DL [H.264/1080p]", "Гангстерленд / MobLand", "h264", 1080, true},
		{"MobLand S02E01 WEB-DL [HEVC/2160p]", "MobLand", "h265", 2160, true},
		{"MobLand S02E01 WEB-DL [H265/2160p]", "MobLand", "h265", 2160, true},
		{"Nocturne S01E01 1080p/H.264 WEB-DL", "Nocturne", "h264", 1080, true},
		{"Ноктюрн / Nocturne (2026) WEB-DL [H.265/2160p]", "Ноктюрн / Nocturne", "h265", 2160, false},
		{"Nocturne 1080p/H.264 WEB-DL", "Nocturne", "h264", 1080, false},
		// A slash inside a real title stays.
		{"AC/DC S01E01 1080p WEB-DL", "AC/DC", "", 1080, true},
		{"Face/Off 1997 1080p BluRay", "Face/Off", "", 1080, false},
		{"Fate/stay night - S01E01 [HEVC/1080p]", "Fate/stay night", "h265", 1080, true},
	} {
		p := Parse(c.name, Hints{Show: c.show})
		if p.Title.Value != c.title || p.Resolution.Value != c.res || p.Codec.Value != c.codec || p.IsShow() != c.show {
			t.Errorf("%q: got title %q, %dp %q, show %v", c.name, p.Title.Value, p.Resolution.Value, p.Codec.Value, p.IsShow())
		}
	}
	// Two resolutions joined by a slash say neither.
	if p := Parse("MobLand S02E01 WEB-DL [1080p/2160p]", Hints{Show: true}); p.Resolution.Conf == Sure {
		t.Errorf("two resolutions read as sure: %+v", p.Resolution)
	}
}

// A bracket that holds only the pair is not the release group (#3184).
func TestIssue3184PairIsNotTheGroup(t *testing.T) {
	for _, n := range []string{"Nocturne 2026 WEB-DL [H265/2160p]", "MobLand S02E01 WEB-DL [1080p/H264]"} {
		if p := Parse(n, Hints{}); p.Group.Value != "" || p.Resolution.Value == 0 {
			t.Errorf("%q: group %q, %dp", n, p.Group.Value, p.Resolution.Value)
		}
	}
}
