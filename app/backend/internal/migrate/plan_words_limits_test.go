package migrate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func numberedWords(n int) []any {
	var in []any
	for i := 0; i < n; i++ {
		in = append(in, fmt.Sprintf("word%d", i))
	}
	return in
}

func rulesOf(p *Plan) *RulesPlan {
	for _, g := range p.Groups {
		for _, it := range g.Items {
			if it.Rules != nil && it.Rules.Body != nil {
				return it.Rules
			}
		}
	}
	return nil
}

// A word list is read whole up to what one trait holds, and one more word is
// kept so that a longer list can be told apart: the words now refuse or
// require Releases, so a list cut short would let some through or refuse
// what the old app takes.
func TestWordsKeepWhatATraitHolds(t *testing.T) {
	if got := words(numberedWords(mediafiles.SpecMaxTests)); len(got) != mediafiles.SpecMaxTests {
		t.Errorf("%d of %d words kept", len(got), mediafiles.SpecMaxTests)
	}
	if got := words(numberedWords(mediafiles.SpecMaxTests + 70)); len(got) != mediafiles.SpecMaxTests+1 {
		t.Errorf("a longer list kept %d words, want one more than a trait holds", len(got))
	}
	text := strings.Join(strings.Fields(strings.Repeat("a ", 120)), ",")
	if got := words(text); len(got) != 120 {
		t.Errorf("a text list kept %d of 120 words", len(got))
	}
}

// A list longer than a trait holds keeps its profile behind with the reason,
// where it used to come over with the first words only.
func TestPlanReleaseWordsTooLongStayBehind(t *testing.T) {
	long := Named{ID: 1, Name: "Long", Settings: map[string]any{"enabled": true, "ignored": words(numberedWords(mediafiles.SpecMaxTests + 20))}}
	full := Named{ID: 2, Name: "Full", Settings: map[string]any{"enabled": true, "required": words(numberedWords(mediafiles.SpecMaxTests))}}
	p := BuildPlan([]Input{{ID: 1, Snap: wordsSnapshot([]Named{long, full})}}, Choices{})
	n, ok := notMoved(p, "sonarr release_profiles[0]")
	if !ok || !strings.Contains(n.Why, "more than 250 words") {
		t.Errorf("long list: %+v (%v)", n, ok)
	}
	if _, ok := notMoved(p, "sonarr release_profiles[1]"); ok {
		t.Errorf("a list that fits stayed behind: %+v", p.NotMoved)
	}
	rp := rulesOf(p)
	if rp == nil || len(rp.Words) != 1 || len(rp.Words[0].Specs) != mediafiles.SpecMaxTests || rp.Words[0].Never {
		t.Fatalf("rules %+v", rp)
	}
}

// Sonarr and Radarr match a word that opens with (? as plain text, so it
// never matched there; here it is a pattern, so the plan says it differs.
func TestPlanReleaseWordsFlagGroupIsNoted(t *testing.T) {
	s := wordsSnapshot([]Named{{ID: 3, Name: "Upscales", Settings: map[string]any{"enabled": true,
		"ignored": []any{"(?i)ai[ .]upscale", "/(?i)uprez/", "cam"}}}})
	rp := rulesOf(BuildPlan([]Input{{ID: 1, Snap: s}}, Choices{}))
	if rp == nil {
		t.Fatal("no rules")
	}
	var noted []string
	for _, n := range rp.Notes {
		if strings.Contains(n, "opens with (?") {
			noted = append(noted, n)
		}
	}
	if len(noted) != 1 || !strings.Contains(noted[0], "(?i)ai[ .]upscale") {
		t.Errorf("notes %q", rp.Notes)
	}
}
