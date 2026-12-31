package sources

import (
	"encoding/json"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A show's list can be narrowed to what each Release holds, as its name was
// read when it was found.
func TestReleaseViewHolds(t *testing.T) {
	view := func(name string, h releasename.Hints) ReleaseView {
		return releaseView(domain.Release{Name: name, Parsed: toMap(releasename.Parse(name, h))})
	}
	for name, want := range map[string]string{
		"Copper.Valley.S01E02.1080p.WEB-DL-GRP":              "single",
		"The.Late.Lamp.Show.2025.03.14.720p.WEB-GRP":         "single",
		"[Group] Starfall Kitchen - 112 [1080p]":             "single",
		"Copper.Valley.S00E03.1080p.WEB-DL-GRP":              "single",
		"[Group] Starfall Kitchen OVA 02 [1080p]":            "single",
		"Copper.Valley.S01E02E03.1080p.WEB-DL-GRP":           "multi",
		"Copper.Valley.S01E01-E10.COMPLETE.1080p.WEB-DL-GRP": "multi",
		"[Group] Starfall Kitchen - 01-12 [1080p]":           "multi",
		"Copper.Valley.S01.1080p.BluRay-GRP":                 "season_pack",
		"Copper.Valley.S01.COMPLETE.1080p.BluRay-GRP":        "season_pack",
		"Copper.Valley.S01":                                  "season_pack",
		"Copper.Valley.S00.1080p.WEB-DL-GRP":                 "season_pack",
		"Copper.Valley.S01-S03.1080p.BluRay-GRP":             "multi_season",
		"Copper Valley Seasons 1, 2 and 3 1080p BluRay-GRP":  "multi_season",
		"Copper.Valley.Complete.Series.1080p.BluRay-GRP":     "multi_season",
		"Copper.Valley.Complete.1080p.BluRay-GRP":            "",
		"Copper.Valley.1080p.BluRay-GRP":                     "",
	} {
		if got := view(name, releasename.Hints{Show: true}).Holds; got != want {
			t.Errorf("%s holds %q, want %q", name, got, want)
		}
	}
	if got := view("Some.Movie.2019.1080p.BluRay.x264-GRP", releasename.Hints{}).Holds; got != "" {
		t.Errorf("a movie holds %q", got)
	}
	if got := view("Artist-Album-2020-FLAC-24BIT-GRP", releasename.Hints{Music: true}).Holds; got != "" {
		t.Errorf("an album holds %q", got)
	}
	if got := releaseView(domain.Release{Name: "Copper.Valley.S01E02"}).Holds; got != "" {
		t.Errorf("no stored reading holds %q", got)
	}
}

// The view shows what the judge read, not a fresh guess.
func TestReleaseViewRead(t *testing.T) {
	for _, name := range []string{
		"Some.Movie.2019.UHDBD.2160p.REMUX.HEVC.DTS-HD.MA.7.1-GRP",
		"Some.Movie.2019.1080p.BluRay.x264-GRP",
		"Show.S01E02.720p.WEB-DL.DDP5.1.H.264-NTb",
		"Artist-Album-2020-FLAC-24BIT-GRP",
	} {
		p := releasename.Parse(name, releasename.Hints{})
		b, _ := json.Marshal(p)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		v := releaseView(domain.Release{Name: name, Parsed: m})
		if p.Resolution.Value != 0 && (v.Read == nil || v.Read.Resolution != p.Resolution.Value) {
			t.Errorf("%s: resolution %v, judge read %d", name, v.Read, p.Resolution.Value)
		}
		if v.Read != nil && v.Read.Source != p.Source.Value {
			t.Errorf("%s: source %q, judge read %q", name, v.Read.Source, p.Source.Value)
		}
	}
	if v := releaseView(domain.Release{Name: "x"}); v.Read != nil {
		t.Errorf("no stored reading should send no read, got %+v", v.Read)
	}
}
