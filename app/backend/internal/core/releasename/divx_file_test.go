package releasename

import "testing"

// A lower-case ".divx" at the end is a video file's extension.
func TestParseDivxFile(t *testing.T) {
	for name, want := range map[string]struct {
		title, codec, group string
		season, episode     int
	}{
		"Harbor Lights - S01E01 - The Long Way Home.divx": {"Harbor Lights", "divx", "", 1, 1},
		"Harbor.Lights.S01E02.DVDRip.XviD-GRP.divx":       {"Harbor Lights", "xvid", "GRP", 1, 2},
		"Harbor.Lights.S01E03.720p.WEB.x264-GRP.divx":     {"Harbor Lights", "h264", "GRP", 1, 3},
		"Copper Valley (2004).divx":                       {"Copper Valley", "divx", "", 0, 0},
		"copper.valley.2004.dvdrip.divx":                  {"copper valley", "divx", "", 0, 0},
	} {
		r := Parse(name, Hints{})
		if r.Title.Value != want.title || r.Codec.Value != want.codec || r.Group.Value != want.group || r.IsShow() != (want.season > 0) {
			t.Errorf("%s: title %q, codec %q, group %q, show %v", name, r.Title.Value, r.Codec.Value, r.Group.Value, r.IsShow())
		}
		if want.season > 0 && (r.Show == nil || len(r.Show.Episodes) != 1 || r.Show.Episodes[0] != want.episode) {
			t.Errorf("%s: show %+v", name, r.Show)
		}
	}
	if r := Parse("Copper.Valley.2004.x264.divx.ts", Hints{}); r.Title.Value != "Copper Valley" || r.Source.Value == "telesync" {
		t.Errorf("divx.ts: title %q, source %q", r.Title.Value, r.Source.Value)
	}
	if r := Parse("Copper.Valley.2004.exe.divx", Hints{}); !r.Has("executable") {
		t.Error("a program before the extension is not seen")
	}
}

// "DivX" in a release name is the codec, not an extension.
func TestParseDivxCodecStays(t *testing.T) {
	for _, name := range []string{"Copper.Valley.2004.DVDRip.DivX", "Copper.Valley.2004.DVDRip.DIVX", "Copper.Valley.2004.DVDRip.DivX-GRP", "Copper.Valley.2004.DVDRip.DivX.avi"} {
		r := Parse(name, Hints{})
		if r.Title.Value != "Copper Valley" || r.Year.Value != 2004 || r.Source.Value != "dvd" || r.Codec.Value != "divx" {
			t.Errorf("%s: title %q, year %d, source %q, codec %q", name, r.Title.Value, r.Year.Value, r.Source.Value, r.Codec.Value)
		}
	}
	for name, want := range map[string]bool{`[1/8] "Harbor Lights - 02.divx" yEnc`: true, `[1/8] "Harbor Lights - 02.DivX" yEnc`: false} {
		if _, ok := QuotedFile(name); ok != want {
			t.Errorf("%s: a file %v, want %v", name, ok, want)
		}
	}
	if r := Parse("Copper.Valley.2004.DivX.TS", Hints{}); r.Source.Value != "telesync" || r.Codec.Value != "divx" {
		t.Errorf("DivX.TS: source %q, codec %q", r.Source.Value, r.Codec.Value)
	}
}
