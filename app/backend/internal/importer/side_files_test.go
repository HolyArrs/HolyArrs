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
		s, _, _ = strings.Cut(s, "-") // as the real one does: "ha-ng" gives ha
		return map[string]string{"somali": "so", "hausa": "ha", "ibo": "ig", "en": "en", "eng": "en", "english": "en", "fr": "fr", "french": "fr", "de": "de", "be": "be", "mt": "mt", "so": "so", "som": "so", "ha": "ha", "yo": "yo", "yor": "yo", "sv": "sv"}[s]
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
	} {
		if got := targetsOf(sideFilesFor("/d/"+c[0], "/lib/M/M.mkv", []string{"/d/" + c[1]}, true, false, []string{"srt"})); got != c[2] {
			t.Errorf("%s beside %s: got %s, want %s", c[1], c[0], got, c[2])
		}
	}
}

// "So", "Ha", "Yo" and the Swedish "som" are everyday words: only at the end of
// a name do they say Somali, Hausa or Yoruba.
func TestSideFilesEverydayWordIsNoLanguage(t *testing.T) {
	for _, c := range [][3]string{
		{"So.I.Married.an.Example.1993.1080p.mkv", "So.I.Married.an.Example.1993.srt", "M.srt"},
		{"So.I.Married.an.Example.1993.1080p.mkv", "So.I.Married.an.Example.1993.en.srt", "M.en.srt"},
		{"So.I.Married.an.Example.1993.1080p.mkv", "So.I.Married.an.Example.1993.som.srt", "M.so.srt"},
		{"a1b2c3.mkv", "So.I.Married.an.Example.1993.en.srt", "M.en.srt"},
		{"a1b2c3.mkv", "Ha.Ha.Example.1993.srt", "M.srt"},
		{"a1b2c3.mkv", "Yo-Yo.Example.fr.srt", "M.fr.srt"},
		{"Yo-Yo.1993.mkv", "yo-yo.srt", "M.srt"},
		{"Yor.Example.1983.mkv", "Yor.Example.1983.fr.srt", "M.fr.srt"},
		{"Man.som.exempel.2009.mkv", "Man.som.exempel.2009.sv.srt", "M.sv.srt"},
		{"Movie.2016.mkv", "Movie.2016.so.srt", "M.so.srt"},
		{"Movie.2016.mkv", "Movie.2016.so.forced.srt", "M.so.forced.srt"},
		{"Movie.2016.1080p.mkv", "Movie.2016.yo.1.srt", "M.yo.srt"},
		{"Movie.mkv", "Movie.so.1.srt", "M.so.srt"},
		{"Movie.2016.1080p.mkv", "2_som.srt", "M.so.srt"},
		{"Movie.2016.1080p.mkv", "4_ha.sdh.srt", "M.ha.hi.srt"},
		{"The.Somali.Captain.2013.1080p.mkv", "The.Somali.Captain.2013.en.srt", "M.en.srt"},
		{"The.Somali.Captain.2013.1080p.mkv", "The.Somali.Captain.2013.srt", "M.srt"},
		{"Movie.2016.1080p.mkv", "2_Somali.srt", "M.so.srt"},
		{"So.Example.1993.1080p.mkv", "So.Example.1993.so.srt", "M.so.srt"},
		{"Artist - So (1986) 1080p.mkv", "Artist - So.srt", "M.srt"},
		{"a1b2c3.mkv", "Artist - So.srt", "M.srt"},
		{"Movie.2016.mkv", "Movie.2016.ha-NG.srt", "M.ha.srt"},
		{"Movie.2016.mkv", "Movie.2016.so.default.srt", "M.so.srt"},
	} {
		if got := targetsOf(sideFilesFor("/d/"+c[0], "/lib/M/M.mkv", []string{"/d/" + c[1]}, true, false, []string{"srt"})); got != c[2] {
			t.Errorf("%s beside %s: got %s, want %s", c[1], c[0], got, c[2])
		}
	}
	for _, c := range [][2]string{{"Show.S01E02.So.Long.en.srt", "M.en.srt"}, {"Show.S01E02.So.Long.srt", "M.srt"}, {"Show.S01E02.Den.som.vet.sv.srt", "M.sv.srt"}, {"Show.S01E02.som.srt", "M.so.srt"}, {"Show.S01E02.Yo-Yo.srt", "M.srt"}, {"Show - S01E02 - So.srt", "M.srt"}, {"Show - S01E02.so.srt", "M.so.srt"}} {
		if got := targetsOf(sideFilesFor("/d/Show.S01E02.1080p.mkv", "/lib/M/M.mkv", []string{"/d/" + c[0]}, false, true, []string{"srt"})); got != c[1] {
			t.Errorf("%s: got %s, want %s", c[0], got, c[1])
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
