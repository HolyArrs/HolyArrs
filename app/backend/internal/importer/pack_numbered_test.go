package importer

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const harbourPack = "Iron.Harbour.S01.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos-GRP"

func harbourEpisodes() []Episode {
	var eps []Episode
	for i, name := range []string{"The Long Road", "Salt Bread", "The Apprentice", "Seven", "Under the Old Bridge", "The Morning After"} {
		n := i + 1
		eps = append(eps, Episode{Ref: mediafiles.EpisodeRef{ItemID: int64(n), Season: 1, Episode: n}, Name: name, SlotID: int64(10 + n), Wanted: true})
	}
	return append(eps, Episode{Ref: mediafiles.EpisodeRef{ItemID: 21, Season: 2, Episode: 1}, Name: "Next Year", SlotID: 21, Wanted: true})
}

func TestPackSeasonOf(t *testing.T) {
	for name, want := range map[string]int{
		harbourPack:                            1,
		"Show.Season.2.1080p.WEB-DL.H264-GRP":  2,
		"Show.S01-S02.1080p.WEB-DL.H264-GRP":   0,
		"Show.S01E01.1080p.WEB-DL.H264-GRP":    0,
		"Some.Movie.2024.1080p.BluRay.x264-GR": 0,
		"":                                     0,
	} {
		if got := packSeasonOf(name); got != want {
			t.Errorf("packSeasonOf(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestPackEpisodeNumber(t *testing.T) {
	eps := harbourEpisodes()
	for stem, want := range map[string]int{
		"01. The Long Road":                  1,
		"02. Salt Bread":                     2,
		"03 - The Apprentice":                3,
		"E04 Seven":                          4,
		"Episode 5 - Under the Old Bridge":   5,
		"06":                                 6,
		"The Morning After":                  6,
		"01. The Long-Road":                  1,
		"01. A title the list does not know": 1,
		"07. Next Year":                      0, // no seventh episode in season 1
		"01. The Apprentice":                 0, // the title names episode 3
		"Next Year":                          0, // a title of another season
		"Behind the Scenes":                  0,
		"1x01 The Long Road":                 0,
		"2160p":                              0,
	} {
		if got := packEpisodeNumber(stem, 1, eps); got != want {
			t.Errorf("packEpisodeNumber(%q) = %d, want %d", stem, got, want)
		}
	}
}

func TestPackEpisodeName(t *testing.T) {
	for _, c := range []struct{ pack, want string }{
		{harbourPack, "Iron.Harbour.S01E03.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos-GRP"},
		{"Show.S1.720p.HDTV.x264-GRP", "Show.S01E03.720p.HDTV.x264-GRP"},
		{"Show Season 1 1080p WEB-DL", "Show S01E03 1080p WEB-DL"},
		{"Show.Complete.1080p.WEB-DL", ""},
	} {
		if got := packEpisodeName(c.pack, 1, 3); got != c.want {
			t.Errorf("packEpisodeName(%q) = %q, want %q", c.pack, got, c.want)
		}
	}
}

// A one-season pack whose files are named "01. Title.mkv" fills each episode
// by its number; samples, bonus videos and numbers past the season do not.
// With more than one season in the pack, a bare number says nothing.
func TestPlanNumberedSeasonPack(t *testing.T) {
	files := []string{"01. The Long Road.mkv", "02. Salt Bread.mkv", "03. The Apprentice.mkv", "04. Seven.mkv",
		"05. Under the Old Bridge.mkv", "06. The Morning After.mkv", "07. Featurette.mkv", "Sample/01. The Long Road.mkv", "08. Next Year.mkv"}
	plan := func(pack string) []mediafiles.PlanStep {
		var cands []Candidate
		for i, f := range files {
			cands = append(cands, Candidate{Path: "/dl/" + pack + "/" + f, Size: int64(1000 - i)})
		}
		ns := mediafiles.NamingDefaults()
		ns.RenameOnImport = true
		return PlanEpisodes(cands, ShowTarget{LibraryPath: "/lib", FolderName: "Iron Harbour",
			Show: mediafiles.TitleRef{Name: "Iron Harbour"}, Order: mediafiles.OrderAired, Naming: &ns, Episodes: harbourEpisodes(), ReleaseName: pack})
	}
	steps := plan(harbourPack)
	for i := range 6 {
		s := steps[i]
		label := "S01E0" + string(rune('1'+i))
		if s.Method != "hardlink" || len(s.TargetSlotIDs) != 1 || s.TargetSlotIDs[0] != int64(11+i) || !strings.Contains(s.TargetPath, label) ||
			!strings.Contains(s.TargetPath, "Season 1") || !strings.Contains(strings.Join(s.Why, "; "), "numbered in the season pack") {
			t.Errorf("%s: %+v", files[i], s)
		}
	}
	for i := 6; i < len(files); i++ {
		if steps[i].Method == "hardlink" {
			t.Errorf("%s was placed: %+v", files[i], steps[i])
		}
	}
	for i, s := range plan("Iron.Harbour.S01-S02.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos-GRP") {
		if s.Method == "hardlink" {
			t.Errorf("multi-season pack placed %s: %+v", files[i], s)
		}
	}
}

// Such a file is recorded under the pack's name with its episode, so it is
// judged at the pack's quality, not as a file of unknown quality.
func TestEpisodeNameOfNumberedPackFile(t *testing.T) {
	tgt := ShowTarget{ReleaseName: harbourPack, Episodes: harbourEpisodes()}
	src := "/dl/" + harbourPack + "/01. The Long Road.mkv"
	name, p := tgt.episodeName(src, releasename.Parse(filepath.Base(src), releasename.Hints{Show: true}))
	if name != "Iron.Harbour.S01E01.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos-GRP" {
		t.Fatalf("name %q", name)
	}
	if p.Resolution.Value != 2160 || p.Source.Value != "remux" || p.Group.Value != "GRP" || len(p.HDR.Value) == 0 {
		t.Fatalf("quality %+v", p)
	}
	if step := mediafiles.StepFor(releasename.Parse(mediafiles.JudgeName(name, nil), releasename.Hints{Show: true})); step != "2160p_remux" {
		t.Fatalf("judged as %q", step)
	}
}

func TestNumberedPackImportsAndByHand(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1, 2, 3}, "01. The Mill.mkv", "02 - Flood.mkv", "E03 Ash.mkv")
	if _, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 3; n++ {
		sl := w.slot(t, n)
		if sl.FileID == nil {
			t.Fatalf("E%d not filled: %+v", n, sl)
		}
		f := w.file(t, *sl.FileID)
		if f.ReleaseName == nil || !strings.Contains(*f.ReleaseName, "S01E0"+string(rune('0'+n))) || f.Quality.Resolution != 1080 || f.Quality.Source == "" {
			t.Fatalf("E%d file %+v", n, f)
		}
	}

	loose := t.TempDir()
	write(t, filepath.Join(loose, packName, "04. Spring.mkv"), 2048)
	im := &Importer{Store: w.s, SavePath: loose}
	sc, err := im.ScanByHand(ctx, loose)
	if err != nil || len(sc.Files) != 1 {
		t.Fatalf("scan %+v %v", sc, err)
	}
	if g := sc.Files[0].Guess; g.Episode == nil || *g.Episode != 4 || g.SlotID != w.slots[4] || sc.Files[0].Quality == "" {
		t.Fatalf("guess %+v quality %q", g, sc.Files[0].Quality)
	}
	res, err := im.ImportByHand(ctx, []ByHandItem{{Path: sc.Files[0].Path, SlotID: w.slots[4]}}, domain.System)
	if err != nil || res[0].Outcome != "placed" {
		t.Fatalf("by hand %+v %v", res, err)
	}
	f := w.file(t, res[0].FileID)
	if f.ReleaseName == nil || *f.ReleaseName != "Copper.Valley.S01E04.1080p.WEB.H264-HOLYARRS" || f.Quality.Resolution != 1080 {
		t.Fatalf("by-hand file %+v", f)
	}
}
