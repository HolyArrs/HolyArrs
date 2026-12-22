package mediafiles

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// enSubs sets one trait that needs English subtitles and nothing else.
func enSubs(t *testing.T) PickRulesBody {
	t.Helper()
	SetOwnTraits([]OwnTrait{{Meta: database.Meta{ID: 1}, Name: "EN subs", Specs: []OwnSpec{
		{Name: "English subtitles", Kind: "subtitle", Value: "en", Required: true},
	}}})
	t.Cleanup(func() { SetOwnTraits(nil) })
	return GoodEveryday()
}

// A subtitle trait that carries the points good enough needs must count in
// the good enough check as it does in the file view and the search, or the
// Slot is never settled.
func TestSubtitlePointsCountForGoodEnough(t *testing.T) {
	rules := enSubs(t)
	rules.Traits = []TraitPoints{{Trait: OwnTraitKey(1), Points: 100}}
	pts := 100
	rules.GoodEnoughPoints = &pts
	name := "Show.S01E01.1080p.WEB-DL.H264-GRP"
	f := File{MediaInfo: map[string]any{"subtitle_languages": []any{"en"}}}
	title := Title{Kind: "show"}
	if p := ScoreOwnedFile(f, name, nil, title, rules).Points; p != 100 {
		t.Fatalf("file view points %d", p)
	}
	if p := CurrentOfOwnedFile(f, name, nil, title, rules).Points; p != 100 {
		t.Fatalf("search current points %d", p)
	}
	if !OwnedFileReachesGoodEnough(f, name, title, rules) {
		t.Fatal("a file with the points good enough needs is not good enough: subtitles are not read")
	}
	if !OwnedReachesGoodEnoughFor(name, f.MediaInfo, title, rules) {
		t.Fatal("same file by name and facts is not good enough")
	}
	f.MediaInfo = map[string]any{"subtitle_languages": []any{}}
	if OwnedFileReachesGoodEnough(f, name, title, rules) {
		t.Fatal("a file known to have no subtitles reaches the points")
	}
}

// A kept subtitle trait must not freeze the file: a Release lists no
// subtitles, so it is not taken to lose them, and a clearly better Release
// still replaces the file.
func TestKeepSubtitleTraitDoesNotFreezeFile(t *testing.T) {
	rules := enSubs(t)
	title := Title{Kind: "show"}
	f := File{MediaInfo: map[string]any{"subtitle_languages": []any{"en"}}}
	name := "Show.S01E01.1080p.WEB-DL.H264-GRP2"
	rel := ReleaseFacts{Name: name, Parse: releasename.Parse(name, hintsFor(rules))}
	cur := CurrentOfOwnedFile(f, "Show.S01E01.480p.DVDRip.x264-GRP", []string{"ja"}, title, rules)
	if !Gains(rel, rules, &cur) {
		t.Fatalf("control (no Keep): 1080p WEB-DL should replace a 480p DVDRip: %s", GainsWhy(rel, rules, &cur))
	}
	rules.Keep = []string{OwnTraitKey(1)}
	if !Gains(rel, rules, &cur) {
		t.Fatalf("a kept subtitle trait stops a better Release: %s", GainsWhy(rel, rules, &cur))
	}
}

// Keep still guards what a Release does list: a trait that also tests the
// audio is lost when the Release is in another language.
func TestKeepSubtitleTraitStillGuardsKnownFacts(t *testing.T) {
	rules := subtitleRules(t)
	rules.Keep = []string{OwnTraitKey(1)}
	f := File{MediaInfo: map[string]any{"subtitle_languages": []any{"en"}}}
	cur := CurrentOfOwnedFile(f, "Show.S01E01.480p.DVDRip.x264-GRP", []string{"ja"}, Title{Kind: "show"}, rules)
	name := "Show.S01E01.ENGLISH.1080p.WEB-DL.H264-GRP2"
	rel := ReleaseFacts{Name: name, Parse: releasename.Parse(name, hintsFor(rules))}
	rel.Parse.Languages = []string{"en"}
	if why := lostTrait(rel, rules.Keep, &cur); why == "" {
		t.Fatal("an English-only Release does not lose the Japanese audio the trait keeps")
	}
	rel.Parse.Languages = []string{"ja"}
	if why := lostTrait(rel, rules.Keep, &cur); why != "" {
		t.Fatalf("a Japanese Release with unknown subtitles loses the trait: %s", why)
	}
}

// A Must-have subtitle trait passes validation and refuses no Release in
// the search, where subtitles are unknown; the library file decides.
func TestMustHaveSubtitleTraitDoesNotRefuseEveryRelease(t *testing.T) {
	rules := enSubs(t)
	rules.MustHave = []string{OwnTraitKey(1)}
	if err := CheckPickRules("x", []string{"show"}, rules); err != nil {
		t.Fatalf("validation: %v", err)
	}
	rel := release(row{Name: "Show.S01E01.1080p.WEB-DL.H264-GRP"})
	v := Judge(rel, setFor(t, rel, nil), rules)
	if slices.Contains(codes(v, "fail"), "hard.must_have:"+OwnTraitKey(1)) {
		t.Fatalf("every Release is refused: %s", dump(v))
	}
}

// A Must-have trait that tests no subtitles never holds a file back from
// good enough, so only subtitle traits change what counts as settled.
func TestMustHaveNameTraitDoesNotChangeGoodEnough(t *testing.T) {
	SetOwnTraits([]OwnTrait{{Meta: database.Meta{ID: 1}, Name: "REMUX", Specs: []OwnSpec{
		{Name: "remux", Kind: "name", Value: "/remux/", Required: true},
	}}})
	t.Cleanup(func() { SetOwnTraits(nil) })
	rules := GoodEveryday()
	rules.MustHave = []string{OwnTraitKey(1)}
	name := "Show.S01E01.1080p.WEB-DL.H264-GRP"
	want := OwnedReachesGoodEnoughFor(name, map[string]any{}, Title{Kind: "show"}, func() PickRulesBody { r := rules; r.MustHave = nil; return r }())
	if got := OwnedReachesGoodEnoughFor(name, map[string]any{}, Title{Kind: "show"}, rules); got != want {
		t.Fatalf("a name Must-have trait changed good enough from %v to %v", want, got)
	}
}

// The settle rule. A file with the wanted audio but no English subtitles is
// not good enough, so its Slot keeps looking. Looking cannot loop: a Release
// lists no subtitles, so one is never taken as the fix and an equal Release
// never replaces the file. Only a Release that lists the subtitles (or an
// ordinary upgrade of the step or points) does, and the replacement is
// probed on import, so it either has them or is judged on its own facts.
func TestSubtitleMustHaveSettles(t *testing.T) {
	rules := subtitleRules(t)
	rules.MustHave = []string{OwnTraitKey(1)}
	title := Title{Kind: "show"}
	file := "The.Lantern.Keepers.2021.JAPANESE.1080p.WEB-DL.H264-GRP"
	for _, info := range []map[string]any{
		{"audio_languages": []any{"ja"}, "subtitle_languages": []any{}},
		{"audio_languages": []any{"ja"}},
	} {
		if OwnedReachesGoodEnoughFor(file, info, title, rules) {
			t.Fatalf("ja audio without English subtitles (%v) is good enough", info)
		}
		f := File{MediaInfo: info}
		cur := CurrentOfOwnedFile(f, file, []string{"ja"}, title, rules)

		same := release(row{Name: "The.Lantern.Keepers.2021.JAPANESE.1080p.WEB-DL.H264-OTHER"})
		if Gains(same, rules, &cur) {
			t.Fatalf("an equal Release with unknown subtitles replaces the file again and again: %s", GainsWhy(same, rules, &cur))
		}

		listed := same
		listed.Parse.SubtitleLanguages = []string{"en"}
		if !Gains(listed, rules, &cur) {
			t.Fatalf("a Release that lists English subtitles does not replace the file: %s", GainsWhy(listed, rules, &cur))
		}
	}
	info := map[string]any{"audio_languages": []any{"ja"}, "subtitle_languages": []any{"en"}}
	if !OwnedReachesGoodEnoughFor(file, info, title, rules) {
		t.Fatal("ja audio with English subtitles is not good enough")
	}
}

// Facts an older version stored keep the subtitle languages under
// "subtitles"; they are read, not treated as a file never inspected.
func TestFileSubtitlesLegacyKey(t *testing.T) {
	cases := []struct {
		facts map[string]any
		want  []string
	}{
		{map[string]any{"subtitles": "en/fr"}, []string{"en", "fr"}},
		{map[string]any{"subtitles": "EN, de"}, []string{"en", "de"}},
		{map[string]any{"subtitles": []any{"en"}}, []string{"en"}},
		{map[string]any{"subtitles": ""}, nil},
		{map[string]any{"subtitles": "en", "subtitle_languages": []any{}}, []string{}},
	}
	for _, c := range cases {
		got := FileSubtitles(c.facts)
		if (got == nil) != (c.want == nil) || !slices.Equal(got, c.want) {
			t.Errorf("%v read as %#v, want %#v", c.facts, got, c.want)
		}
	}
}

// A file whose header was only read in part may hide subtitle tracks, so
// its list, whatever an earlier version stored, says nothing.
func TestFileSubtitlesIncompleteRead(t *testing.T) {
	for _, st := range []string{"partial", "unsupported", "error"} {
		if got := FileSubtitles(map[string]any{"inspection_status": st, "subtitle_languages": []any{}}); got != nil {
			t.Errorf("%s read as %#v, want unknown", st, got)
		}
	}
	if got := FileSubtitles(map[string]any{"inspection_status": "complete", "subtitle_languages": []any{}}); got == nil {
		t.Error("a complete read of a file with no subtitles is unknown")
	}
}
