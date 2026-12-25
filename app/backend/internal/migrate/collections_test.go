package migrate

import (
	"slices"
	"strings"
	"testing"
)

// Radarr adds the new movies of a monitored collection. The import does not
// turn that on here, so each monitored one is listed with the switch to use.
func TestMonitoredCollectionsAreListed(t *testing.T) {
	s := arrReader{kind: Radarr}.build(&arrRows{sets: map[string][]map[string]any{"collections": {
		{"id": 1, "title": "Lab Collection", "monitored": true, "movies": []any{}},
		{"id": 2, "title": "Quiet Collection", "monitored": false},
		{"id": 3, "title": "Backup Collection", "monitored": int64(1)}, // as a backup's row has it
	}}})
	if want := []string{"Lab Collection", "Backup Collection"}; !slices.Equal(s.Collections, want) {
		t.Fatalf("collections %v, want %v", s.Collections, want)
	}
	s.finish()
	p := BuildPlan([]Input{{1, s}}, Choices{})
	var got []string
	for _, n := range p.NotMoved {
		if strings.Contains(n.From, "collections[") {
			got = append(got, n.What)
			if !strings.Contains(n.Why, "Keep complete") {
				t.Errorf("%s: %s", n.What, n.Why)
			}
		}
	}
	if !slices.Equal(got, s.Collections) {
		t.Fatalf("not imported: %v", got)
	}
}
