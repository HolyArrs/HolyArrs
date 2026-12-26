package importer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func init() {
	UseLanguages(func(s string) string {
		return map[string]string{"en": "en", "eng": "en", "english": "en", "fr": "fr", "french": "fr", "de": "de", "be": "be", "mt": "mt", "ht": "ht", "hat": "ht", "haitian": "ht", "mg": "mg", "gd": "gd", "gla": "gd", "sd": "sd", "snd": "sd", "ckb": "ckb"}[s]
	})
}

func targetsOf(sf []sideFile) string {
	var out []string
	for _, f := range sf {
		out = append(out, filepath.Base(f.target))
	}
	return strings.Join(out, ",")
}

func TestSideFilesNameRule(t *testing.T) {
	dir := "/dl/Movie.2020.1080p"
	video := dir + "/Movie.2020.1080p.mkv"
	got := sideFilesFor(video, "/lib/Movie (2020)/Movie (2020).mkv", []string{
		dir + "/Movie.2020.1080p.eng.srt", dir + "/Movie.2020.1080p.fr.forced.srt", dir + "/Other.srt", dir + "/Movie.2020.1080p.nfo",
	}, false, false, []string{"srt"})
	if targetsOf(got) != "Movie (2020).en.srt,Movie (2020).fr.forced.srt" {
		t.Fatalf("got %s", targetsOf(got))
	}
}

func TestSideFilesEpisodeRuleAndLanguageOnlyPack(t *testing.T) {
	dir := "/dl/Show.S01.1080p"
	video := dir + "/Show.S01E02.1080p.mkv"
	cands := []string{dir + "/Show.S01E02.English.srt", dir + "/Show.S01E03.English.srt", dir + "/English.srt"}
	got := sideFilesFor(video, "/lib/Show/Season 01/Show - S01E02.mkv", cands, false, true, []string{"srt"})
	if targetsOf(got) != "Show - S01E02.en.srt" {
		t.Fatalf("got %s", targetsOf(got))
	}
}

func TestSideFilesSingleVideoAndSubsFolder(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"Movie.mkv", "Sample/movie-sample.mkv", "Subs/2_English.srt", "Subs/3_English.srt", "Subs/4_French.srt", "readme.txt"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cands, real, all := sideCandidates(dir)
	if real != 1 || all != 1 {
		t.Fatalf("videos %d of %d", real, all) // the Sample folder is not walked
	}
	got := sideFilesFor(filepath.Join(dir, "Movie.mkv"), "/lib/M/M.mkv", cands, true, false, []string{"srt"})
	if targetsOf(got) != "M.en.srt,M.en.1.srt,M.fr.srt" {
		t.Fatalf("got %s", targetsOf(got))
	}
	// Without the single-video rule, names that do not match are not taken.
	if got := sideFilesFor(filepath.Join(dir, "Movie.mkv"), "/lib/M/M.mkv", cands, false, false, []string{"srt"}); len(got) != 0 {
		t.Fatalf("got %s", targetsOf(got))
	}
}

// "Be" and "Mt" in a title are English words, not Belarusian or Maltese (#2954).
func TestSideFilesTitleWordIsNoLanguage(t *testing.T) {
	for _, c := range [][3]string{
		{"How.to.Be.Single.2016.1080p.mkv", "How.to.Be.Single.2016.eng.srt", "M.en.srt"},
		{"How.to.Be.Single.2016.1080p.mkv", "How.to.Be.Single.2016.srt", "M.srt"},
		{"Mt. Example (2020) 1080p.mkv", "mt example 2020 french forced.srt", "M.fr.forced.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.be.srt", "M.be.srt"},
		{"How.to.Be.Single.2016.mkv", "How.to.Be.Single.2016.be.srt", "M.be.srt"},
		{"Movie.2016.mkv", "2_mt.srt", "M.mt.srt"},
		{"The.Hat.2016.1080p.mkv", "The.Hat.2016.eng.srt", "M.en.srt"},
		{"The.Hat.2016.1080p.mkv", "The.Hat.2016.srt", "M.srt"},
		{"The.Hat.2016.1080p.mkv", "The.Hat.2016.1080p.hat.srt", "M.ht.srt"},
		{"3f9a1c.mkv", "The.Hat.srt", "M.srt"},
		{"3f9a1c.mkv", "The.Hat.2016.en.srt", "M.en.srt"},
		{"3f9a1c.mkv", "The.Haitian.2016.en.srt", "M.en.srt"},
		{"3f9a1c.mkv", "Show.S01E05.Hat-Trick.en.srt", "M.en.srt"},
		{"3f9a1c.mkv", "Show.S01E05.Dad's.Hat.srt", "M.srt"},
		{"3f9a1c.mkv", "Hat-Trick.srt", "M.srt"},
		{"3f9a1c.mkv", "gd-movie-1080p.srt", "M.srt"},
		{"3f9a1c.mkv", "2_hat.srt", "M.ht.srt"},
		{"3f9a1c.mkv", "Haitian Creole [SDH].srt", "M.ht.hi.srt"},
		{"3f9a1c.mkv", "2_sd_forced.srt", "M.sd.forced.srt"},
		{"3f9a1c.mkv", "3_ckb.srt", "M.ckb.srt"},
		{"Movie.2016.480p.mkv", "Movie.2016.SD.srt", "M.srt"},
		{"Movie.2016.480p.mkv", "Movie.2016.480p.SD.x264.srt", "M.srt"},
		{"Movie.2016.480p.mkv", "Movie.2016.SD.fr.srt", "M.fr.srt"},
		{"Movie.2016.480p.mkv", "Movie.2016.SD-GRP.en.srt", "M.en.srt"},
		{"Movie.2016.480p.mkv", "Movie.2016.snd.srt", "M.sd.srt"},
		{"Movie.2016.mkv", "Movie.2016.SD.en.srt", "M.en.srt"},
		{"Movie.2016.mkv", "Movie.2016.MG.en.srt", "M.en.srt"},
		{"Movie.2016.mkv", "Movie.2016.gd.srt", "M.gd.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.1080p.ht.1.srt", "M.ht.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.1080p.ht_HT.srt", "M.ht.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.1080p.sd_PK.forced.srt", "M.sd.forced.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.1080p.sd_IN.srt", "M.sd.srt"}, // "in" is also an old code of Indonesian
		{"Movie.2016.1080p.mkv", "Movie.2016.1080p.mg.default.srt", "M.mg.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.ht.srt", "M.srt"}, // not the video's whole name: could be a group
		{"3f9a1c.mkv", "Hat.2016.srt", "M.srt"},
		{"Movie.2016.1080p-MG.mkv", "Movie.2016.1080p-MG.srt", "M.srt"},
		{"Movie.2016.1080p-MG.mkv", "Movie 2016 1080p MG.srt", "M.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.1080p.WEB-DL.H.264.MG.srt", "M.srt"},
	} {
		if got := targetsOf(sideFilesFor("/d/"+c[0], "/lib/M/M.mkv", []string{"/d/" + c[1]}, true, false, []string{"srt"})); got != c[2] {
			t.Errorf("%s beside %s: got %s, want %s", c[1], c[0], got, c[2])
		}
	}
}

func sideStore(t *testing.T) *database.Store {
	t.Helper()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSideFilesSettings(t *testing.T) {
	ctx := context.Background()
	s := sideStore(t)
	if got := ReadSideFiles(ctx, s.Read()); got.On || strings.Join(got.Types, ",") != "srt" {
		t.Fatalf("default %+v", got)
	}
	if _, err := SaveSideFiles(ctx, s, SideFiles{On: true, Types: []string{"SRT", ".ass", "srt"}}, domain.System); err != nil {
		t.Fatal(err)
	}
	if got := ReadSideFiles(ctx, s.Read()); !got.On || strings.Join(got.Types, ",") != "srt,ass" {
		t.Fatalf("saved %+v", got)
	}
	for _, bad := range [][]string{{}, {"mkv"}, {"s/rt"}, {"toolongtype"}} {
		if _, err := SaveSideFiles(ctx, s, SideFiles{Types: bad}, domain.System); !errors.Is(err, ErrSideFileTypes) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
}

// Placing: off does nothing; on links or copies each side file beside its
// video and never replaces a file already in the Library.
func TestPlaceSideFiles(t *testing.T) {
	ctx := context.Background()
	s := sideStore(t)
	dl, lib := t.TempDir(), t.TempDir()
	video := filepath.Join(dl, "Movie.2020.mkv")
	for _, f := range []string{video, filepath.Join(dl, "Movie.2020.en.srt"), filepath.Join(dl, "Movie.2020.fr.srt")} {
		if err := os.WriteFile(f, []byte(filepath.Base(f)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(lib, "Movie (2020).mkv")
	if err := os.WriteFile(target, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(lib, "Movie (2020).fr.srt")
	if err := os.WriteFile(keep, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	copied := 0
	im := &Importer{Store: s, Ops: Ops{Link: func(string, string) error { return errors.New("another disk") }, Copy: func(src, dst string) error {
		copied++
		return copyFile(src, dst)
	}}}
	plan := []mediafiles.PlanStep{{SourceFile: video, TargetPath: target, Method: "hardlink"}}
	res := []mediafiles.PlaceResult{{SourceFile: video, Outcome: "placed", PlacedBy: "copy"}}
	im.placeSideFiles(ctx, dl, plan, res, false, nil)
	if _, err := os.Stat(filepath.Join(lib, "Movie (2020).en.srt")); err == nil {
		t.Fatal("placed while off")
	}
	if _, err := SaveSideFiles(ctx, s, SideFiles{On: true, Types: []string{"srt"}}, domain.System); err != nil {
		t.Fatal(err)
	}
	im.placeSideFiles(ctx, dl, plan, res, false, nil)
	if b, err := os.ReadFile(filepath.Join(lib, "Movie (2020).en.srt")); err != nil || string(b) != "Movie.2020.en.srt" {
		t.Fatalf("en %q %v", b, err)
	}
	if b, _ := os.ReadFile(keep); string(b) != "mine" {
		t.Fatalf("the Library file was replaced: %q", b)
	}
	if copied != 1 {
		t.Fatalf("copied %d", copied)
	}
	// On the same disk it is linked.
	linked := 0
	im.Ops = Ops{Link: func(a, b string) error { linked++; return os.Link(a, b) }}
	_ = os.Remove(filepath.Join(lib, "Movie (2020).en.srt"))
	im.placeSideFiles(ctx, dl, plan, res, false, nil)
	if linked != 1 {
		t.Fatalf("linked %d", linked)
	}
}

// #1615: subtitles named after "x" still go with "x.mkv.ts" in a pack.
func TestSideFilesInnerExtension1615(t *testing.T) {
	dir := "/dl/Movie.2020"
	got := sideFilesFor(dir+"/Movie.2020.mkv.ts", "/lib/Movie (2020)/Movie (2020).mkv", []string{
		dir + "/Movie.2020.en.srt", dir + "/Movie.2020.mkv.fr.srt", dir + "/Other.srt",
	}, false, false, []string{"srt"})
	if targetsOf(got) != "Movie (2020).en.srt,Movie (2020).fr.srt" {
		t.Fatalf("got %s", targetsOf(got))
	}
}
