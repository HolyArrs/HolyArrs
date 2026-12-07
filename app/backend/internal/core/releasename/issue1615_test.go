package releasename

import "testing"

// #1615: a ".ts" after a video extension is an extension, not telesync.
func TestParseDoubleVideoExtension1615(t *testing.T) {
	for _, n := range []string{"The.Animatrix.2003.1080p.WEB-DL.x264-GRP.mkv.ts", "The.Animatrix.2003.1080p.WEB-DL.x264-GRP.mp4.m2ts"} {
		r := Parse(n, Hints{})
		if r.Title.Value != "The Animatrix" || r.Source.Value != "web_dl" || r.Group.Value != "GRP" {
			t.Errorf("%s: got title %q source %q group %q", n, r.Title.Value, r.Source.Value, r.Group.Value)
		}
	}
	if r := Parse("Some.Movie.2023.TS", Hints{}); r.Source.Value != "telesync" {
		t.Errorf("a lone TS is still telesync, got %q", r.Source.Value)
	}
}
