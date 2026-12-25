package migrate

import (
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func wordsSnapshot(profiles []Named) *Snapshot {
	return &Snapshot{Kind: Sonarr, Address: "http://sonarr:8989",
		Folders:         []Folder{{Path: "/tv"}},
		QualityProfiles: []Profile{{ID: 1, Name: "HD", Qualities: []string{"WEBDL-1080p"}, CutoffQualities: []string{"WEBDL-1080p"}, UpgradeAllowed: true}},
		ReleaseProfiles: profiles}
}

// A release profile that applies to every title comes over as a Never trait
// for its ignored words and a Must have trait for its required ones, on the
// imported Pick rules; a /pattern/ is kept as written and a plain word is
// matched as text.
func TestPlanReleaseWordsBecomeTraits(t *testing.T) {
	s := wordsSnapshot([]Named{{ID: 7, Name: "Block AI Upscales", Settings: map[string]any{"enabled": true,
		"ignored":  []any{"ai upscale", "/up[ -]?rez/"},
		"required": []any{"x265"}}}})
	p := BuildPlan([]Input{{ID: 1, Snap: s}}, Choices{})
	if _, ok := notMoved(p, "sonarr release_profiles[0]"); ok {
		t.Fatalf("release words were left behind: %+v", p.NotMoved)
	}
	if !slices.Contains(p.Mapped, "sonarr release_profiles[0]") {
		t.Fatalf("release words not mapped: %v", p.Mapped)
	}
	var rp *RulesPlan
	for _, g := range p.Groups {
		for _, it := range g.Items {
			if it.Rules != nil && it.Rules.Body != nil {
				rp = it.Rules
			}
		}
	}
	if rp == nil || len(rp.Words) != 2 {
		t.Fatalf("rules %+v", rp)
	}
	var never, must int
	for _, w := range rp.Words {
		switch {
		case w.Never && strings.Contains(w.Name, "must not contain"):
			never++
			if len(w.Specs) != 2 || w.Specs[0].Value != `ai upscale` || w.Specs[1].Value != `up[ -]?rez` || w.Specs[0].Kind != "name" {
				t.Errorf("never specs %+v", w.Specs)
			}
		case !w.Never && strings.Contains(w.Name, "must contain"):
			must++
		}
		for _, sp := range w.Specs {
			if _, err := mediafiles.CompileSpecPattern(sp.Value); err != nil {
				t.Errorf("spec %q: %v", sp.Value, err)
			}
		}
	}
	if never != 1 || must != 1 {
		t.Errorf("never %d must %d: %+v", never, must, rp.Words)
	}
}

// A release profile tied to tags or one indexer cannot be a trait on shared
// Pick rules, so it stays listed with the reason.
func TestPlanReleaseWordsScopedStayBehind(t *testing.T) {
	s := wordsSnapshot([]Named{
		{ID: 1, Name: "Ninjago", Settings: map[string]any{"enabled": true, "ignored": []any{"dragons rising"}, "tags": []any{"ninjago"}}},
		{ID: 2, Name: "One site", Settings: map[string]any{"enabled": true, "ignored": []any{"cam"}, "indexer_ids": []any{int64(4)}}},
		{ID: 3, Name: "Broken", Settings: map[string]any{"enabled": true, "ignored": []any{"/(/"}}},
	})
	p := BuildPlan([]Input{{ID: 1, Snap: s}}, Choices{})
	for i, want := range []string{"certain tags", "one indexer", "could not be read"} {
		from := "sonarr release_profiles[" + string(rune('0'+i)) + "]"
		n, ok := notMoved(p, from)
		if !ok || !strings.Contains(n.Why, want) {
			t.Errorf("%s: %+v (%v), want a reason with %q", from, n, ok, want)
		}
	}
}

// A word written as a pattern with a flag group and no slashes is kept
// whole and read as a pattern, not cut short or matched as text.
func TestPlanReleaseWordsFlagGroupIsAPattern(t *testing.T) {
	term := `(?i)\b(?:ai[ ._-]?upscale|ai[ ._-]?enhanced?|upscaled|4320p|the[ ._-]?upscaler|re-?graded?|uprez|aius|guyzo|br-guyzo)\b`
	specs, ok := wordSpecs([]any{term})
	if !ok || len(specs) != 1 || specs[0].Value != term {
		t.Fatalf("specs %+v ok %v", specs, ok)
	}
	re, err := mediafiles.CompileSpecPattern(specs[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	bad, _ := re.MatchString("Blade Trinity (2004) BluRay 2160p AI Upscale DTS-HD x265-ZAX")
	clean, _ := re.MatchString("Blade.Trinity.2004.1080p.BluRay.x265-ZAX")
	if !bad || clean {
		t.Errorf("pattern %q does not tell an AI upscale from a clean release", specs[0].Value)
	}
	if got := words([]any{term}); len(got) != 1 || got[0] != any(term) {
		t.Errorf("words clipped the term: %v", got)
	}
}

// Sonarr's own release profile page writes a regular expression as
// /pattern/i; the i flag is part of the term, so it must not be read as text
// (a live Sonarr's Block AI Upscales profile was imported as a literal that
// never matched anything).
func TestPlanReleaseWordsSlashPatternWithIFlag(t *testing.T) {
	term := `/\b(?:ai[ ._-]?upscale|upscaled|uprez|guyzo)\b/i`
	specs, ok := wordSpecs([]any{term})
	if !ok || len(specs) != 1 {
		t.Fatalf("specs %+v ok %v", specs, ok)
	}
	re, err := mediafiles.CompileSpecPattern(specs[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"Blade Trinity (2004) BluRay 2160p AI Upscale DTS-HD x265-ZAX": true,
		"Show.S01E01.1080p.WEB.H264-GRP.UPSCALED":                      true,
		"Blade.Trinity.2004.1080p.BluRay.x265-ZAX":                     false,
	} {
		if got, _ := re.MatchString(name); got != want {
			t.Errorf("%q matched %v, want %v (pattern %q)", name, got, want, specs[0].Value)
		}
	}
	if specs, ok := wordSpecs([]any{"/x/"}); !ok || specs[0].Value != "x" {
		t.Errorf("plain slash pattern changed: %+v", specs)
	}
}
