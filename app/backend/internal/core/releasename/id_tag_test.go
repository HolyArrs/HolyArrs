package releasename

import "testing"

// #3290: a media ID tag is no part of the group, title or year.
func TestParseIDTag(t *testing.T) {
	for name, c := range map[string]struct {
		title string
		year  int
		group string
		res   int
	}{
		"Blade Runner (1982) [Bluray-1080p]-GRP {tmdb-78}.mkv":        {"Blade Runner", 1982, "GRP", 1080},
		"Blade Runner (1982) 1080p BluRay {tmdb-78}":                  {"Blade Runner", 1982, "", 1080},
		"Blade Runner (1982) {imdb-tt0083658}":                        {"Blade Runner", 1982, "", 0},
		"Blade Runner (1982) [Remux-2160p] [imdbid-tt0083658]":        {"Blade Runner", 1982, "", 2160},
		"Blade Runner (1982) [tmdbid-78]":                             {"Blade Runner", 1982, "", 0},
		"Blade Runner (1982) [tmdbid=78]":                             {"Blade Runner", 1982, "", 0},
		"Blade Runner {tmdb-78} (1982) 1080p-GRP":                     {"Blade Runner", 1982, "GRP", 1080},
		"Blade Runner (1982) {tmdb-78} [Bluray-1080p]-GRP":            {"Blade Runner", 1982, "GRP", 1080},
		"Blade Runner (1982) 1080p-GRP {imdb-tt0083658} {tmdb-78}":    {"Blade Runner", 1982, "GRP", 1080},
		"Blade Runner (1982) 1080p-GRP {edition-Final Cut} {tmdb-78}": {"Blade Runner", 1982, "GRP", 1080},
		"Blade Runner (1982) 1080p-GRP {tmdb-78} {edition-Final Cut}": {"Blade Runner", 1982, "GRP", 1080},
		"Blade Runner 1982 {tmdb-78}.mkv":                             {"Blade Runner", 1982, "", 0},
		"Blade.Runner.1982.{tmdb-78}.1080p.BluRay.x264-GRP":           {"Blade Runner", 1982, "GRP", 1080},
		"Blade Runner (1982){tmdb-78}1080p.mkv":                       {"Blade Runner", 1982, "", 1080},
		"Spider-Man (2002) {tmdb-557}":                                {"Spider-Man", 2002, "", 0},
		"Blade.Runner.1982.1080p.BluRay.x264-TMDB":                    {"Blade Runner", 1982, "TMDB", 1080},
		"Blade.Runner.1982.1080p.BluRay.x264-78":                      {"Blade Runner", 1982, "78", 1080},
	} {
		p := Parse(name, Hints{})
		if p.Title.Value != c.title || p.Year.Value != c.year || p.Group.Value != c.group || p.Resolution.Value != c.res || p.Original != name {
			t.Errorf("%q: title %q year %d group %q res %d original %q", name, p.Title.Value, p.Year.Value, p.Group.Value, p.Resolution.Value, p.Original)
		}
	}
	p := Parse("Show (2019) - S01E02 - Pilot WEBDL-1080p-GRP {tvdb-12345}.mkv", Hints{})
	if p.Show == nil || p.Title.Value != "Show" || p.Group.Value != "GRP" {
		t.Errorf("show: %q %q %+v", p.Title.Value, p.Group.Value, p.Show)
	}
	Parse("{tmdb-78}", Hints{}) // nothing left is no crash
	Parse("{tmdb-78}.mkv", Hints{Show: true})
}

func TestIsIDTagGroup(t *testing.T) {
	for g, want := range map[string]bool{"78}": true, "tt0083658}": true, "tt0083658": true, "tmdbid-78": true, "imdbid-tt0083658": true, "tmdbid=78": true,
		"GRP": false, "78": false, "TMDB": false, "ttl": false, "tt12": false, "": false} {
		if IsIDTagGroup(g) != want {
			t.Errorf("%q: %v", g, !want)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	for b.Loop() {
		Parse("Blade.Runner.1982.The.Final.Cut.2160p.UHD.BluRay.x265.DV.HDR10.TrueHD.7.1.Atmos-GRP", Hints{})
	}
}
