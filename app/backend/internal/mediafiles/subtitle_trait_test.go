package mediafiles

import (
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// subtitleRules are Pick rules with one trait that wants Japanese audio and
// English subtitles together, as the Japanese-show request asks.
func subtitleRules(t *testing.T) PickRulesBody {
	t.Helper()
	SetOwnTraits([]OwnTrait{{Meta: database.Meta{ID: 1}, Name: "JA audio, EN subs", Specs: []OwnSpec{
		{Name: "Japanese audio", Kind: "language", Value: "ja", Required: true},
		{Name: "English subtitles", Kind: "subtitle", Value: "en", Required: true},
	}}})
	t.Cleanup(func() { SetOwnTraits(nil) })
	rules := GoodEveryday()
	rules.Language = LanguageRule{Wanted: []string{"ja"}, OriginalOK: false}
	rules.Traits = []TraitPoints{{Trait: OwnTraitKey(1), Points: 100}}
	return rules
}

// TestSubtitleTraitOnLibraryFile: a file fits a trait that needs Japanese
// audio and English subtitles only with both, and the file view and the
// search's view of the current file agree.
func TestSubtitleTraitOnLibraryFile(t *testing.T) {
	rules := subtitleRules(t)
	title := Title{Kind: "show"}
	name := "Show.S01E01.1080p.WEB-DL.H264-GRP"
	cases := []struct {
		what  string
		audio []string
		info  map[string]any
		fits  bool
	}{
		{"ja audio, en subs", []string{"ja"}, map[string]any{"subtitle_languages": []any{"en", "fr"}}, true},
		{"ja audio, en subs as strings", []string{"ja"}, map[string]any{"subtitle_languages": []string{"en"}}, true},
		{"ja audio, no subs", []string{"ja"}, map[string]any{"subtitle_languages": []any{}}, false},
		{"ja audio, only de subs", []string{"ja"}, map[string]any{"subtitle_languages": []any{"de"}}, false},
		{"en audio, en subs", []string{"en"}, map[string]any{"subtitle_languages": []any{"en"}}, false},
		{"ja audio, subs not known", []string{"ja"}, map[string]any{}, false},
	}
	for _, c := range cases {
		f := File{MediaInfo: c.info}
		fp := ScoreOwnedFile(f, name, c.audio, title, rules)
		fits := slices.ContainsFunc(fp.Traits, func(ts TraitScore) bool { return ts.Trait == OwnTraitKey(1) })
		if fits != c.fits {
			t.Errorf("%s: fits %v, want %v (%+v)", c.what, fits, c.fits, fp.Traits)
		}
		if cur := CurrentOfOwnedFile(f, name, c.audio, title, rules); cur.Points != fp.Points {
			t.Errorf("%s: a search reads the file as %d points, the file view as %d", c.what, cur.Points, fp.Points)
		}
	}
}

// TestSubtitleTraitNeverFitsRelease: a Release lists no subtitles, so a
// subtitle test is not known there and fits neither as written nor negated.
func TestSubtitleTraitNeverFitsRelease(t *testing.T) {
	rules := subtitleRules(t)
	name := "Show.S01E01.JAPANESE.1080p.WEB-DL.H264-GRP"
	if ok, _ := traitMatches(OwnTraitKey(1), releasename.Parse(name, hintsFor(rules))); ok {
		t.Error("a Release fits a trait that needs subtitles")
	}
	SetOwnTraits([]OwnTrait{{Meta: database.Meta{ID: 2}, Name: "no EN subs", Specs: []OwnSpec{
		{Name: "no English subtitles", Kind: "subtitle", Value: "en", Negate: true, Required: true},
	}}})
	if ok, _ := traitMatches(OwnTraitKey(2), releasename.Parse(name, hintsFor(rules))); ok {
		t.Error("a Release fits a negated subtitle test")
	}
	if cur := CurrentOfFile(name, 0, time.Time{}, []string{"ja"}, rules); cur.Points != 0 {
		t.Errorf("a file with no subtitle list scores %d points", cur.Points)
	}
}

// TestSubtitleSpecValues: any, other-than and negated subtitle tests on a
// file, including a file known to have no subtitles.
func TestSubtitleSpecValues(t *testing.T) {
	test := func(spec OwnSpec, subs []string) bool {
		specs, ok := compileSpecs([]OwnSpec{spec})
		if !ok {
			t.Fatalf("%+v does not compile", spec)
		}
		return specs[0].test("t", releasename.Result{SubtitleLanguages: subs})
	}
	none, en, de := []string{}, []string{"en"}, []string{"de"}
	cases := []struct {
		value  string
		negate bool
		subs   []string
		want   bool
	}{
		{"any", false, en, true},
		{"any", false, none, false},
		{"any", true, none, true},
		{"en", false, en, true},
		{"en", true, none, true},
		{"!en", false, de, true},
		{"!en", false, en, false},
		{"!en", false, none, false},
		{"en", false, nil, false},
		{"en", true, nil, false},
		{"any", true, nil, false},
	}
	for _, c := range cases {
		if got := test(OwnSpec{Kind: "subtitle", Value: c.value, Negate: c.negate}, c.subs); got != c.want {
			t.Errorf("subtitle %q negate %v on %v: %v, want %v", c.value, c.negate, c.subs, got, c.want)
		}
	}
	for _, bad := range []string{"", "!any", "original", "es-419", "xx", "!"} {
		if _, ok := compileSpecs([]OwnSpec{{Kind: "subtitle", Value: bad}}); ok {
			t.Errorf("subtitle %q compiles", bad)
		}
	}
}

// TestCheckOwnSpecsSubtitle: a person's subtitle condition is checked like a
// language one, without the values that mean nothing for a subtitle track.
func TestCheckOwnSpecsSubtitle(t *testing.T) {
	got, err := CheckOwnSpecs([]OwnSpec{{Kind: "subtitle", Value: " !EN "}, {Kind: "subtitle", Value: "Any"}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Value != "!en" || got[0].Name != "subtitle !en" || got[1].Value != "any" {
		t.Errorf("cleaned to %+v", got)
	}
	for _, bad := range []string{"", "!any", "original", "es-419", "klingon"} {
		if _, err := CheckOwnSpecs([]OwnSpec{{Kind: "subtitle", Value: bad}}); err == nil {
			t.Errorf("subtitle %q accepted", bad)
		}
	}
}

func TestSubtitleMustHaveUnknownDuringSearch(t *testing.T) {
	rules := subtitleRules(t)
	rules.MustHave = []string{OwnTraitKey(1)}
	rel := release(row{Name: "The.Lantern.Keepers.2021.JAPANESE.1080p.WEB-DL.H264-GRP"})
	v := Judge(rel, setFor(t, rel, nil), rules)
	if slices.Contains(codes(v, "fail"), "hard.must_have:"+OwnTraitKey(1)) {
		t.Fatalf("unknown release subtitles rejected the candidate: %s", dump(v))
	}

	rel.Parse.SubtitleLanguages = []string{}
	v = Judge(rel, setFor(t, rel, nil), rules)
	if !slices.Contains(codes(v, "fail"), "hard.must_have:"+OwnTraitKey(1)) {
		t.Fatalf("release known to have no subtitles passed must-have: %s", dump(v))
	}
}

func TestSubtitleMustHaveControlsOwnedGoodEnough(t *testing.T) {
	rules := subtitleRules(t)
	rules.MustHave = []string{OwnTraitKey(1)}
	name := "The.Lantern.Keepers.2021.JAPANESE.1080p.WEB-DL.H264-GRP"
	base := map[string]any{"audio_languages": []any{"ja"}}
	if OwnedReachesGoodEnoughFor(name, base, Title{Kind: "show"}, rules) {
		t.Fatal("Japanese file without known English subtitles is good enough")
	}
	base["subtitle_languages"] = []any{}
	if OwnedReachesGoodEnoughFor(name, base, Title{Kind: "show"}, rules) {
		t.Fatal("Japanese file known to have no English subtitles is good enough")
	}
	base["subtitle_languages"] = []any{"en"}
	if !OwnedReachesGoodEnoughFor(name, base, Title{Kind: "show"}, rules) {
		t.Fatal("Japanese file with English subtitles is not good enough")
	}
}

func TestSubtitleKnownCandidateUpgradesMissingFile(t *testing.T) {
	rules := subtitleRules(t)
	rules.MustHave = []string{OwnTraitKey(1)}
	curFile := File{MediaInfo: map[string]any{"subtitle_languages": []any{}}}
	name := "The.Lantern.Keepers.2021.JAPANESE.1080p.WEB-DL.H264-GRP"
	cur := CurrentOfOwnedFile(curFile, name, []string{"ja"}, Title{}, rules)
	rel := release(row{Name: "The.Lantern.Keepers.2021.JAPANESE.1080p.WEB-DL.H264-OTHER"})
	rel.Parse.SubtitleLanguages = []string{"en"}
	v := Judge(rel, setFor(t, rel, &cur), rules)
	if slices.Contains(codes(v, "fail"), "better.good_enough_already") || !slices.Contains(codes(v, "pass"), "better.must_have") {
		t.Fatalf("known-good subtitle candidate did not replace missing subtitles: %s", dump(v))
	}
}

func TestFileSubtitles(t *testing.T) {
	if got := FileSubtitles(nil); got != nil {
		t.Errorf("no facts: %v", got)
	}
	if got := FileSubtitles(map[string]any{"subtitle_languages": []any{}}); got == nil || len(got) != 0 {
		t.Errorf("known to have none: %#v", got)
	}
	if got := FileSubtitles(map[string]any{"subtitle_languages": []any{"en", 3, ""}}); !slices.Equal(got, []string{"en"}) {
		t.Errorf("mixed: %v", got)
	}
}
