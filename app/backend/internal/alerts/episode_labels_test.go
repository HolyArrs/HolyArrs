package alerts

import (
	"slices"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A label read back from an Event says the same thing, for an episode with no
// number too.
func TestEpisodeLabelsReadBack(t *testing.T) {
	labels := []string{"S04E07", "S04"}
	var got []string
	for _, e := range episodesFromLabels(domain.Event{Data: map[string]any{"episodes": append([]string{"junk"}, labels...)}}) {
		got = append(got, e.Label())
	}
	if !slices.Equal(got, labels) {
		t.Fatalf("read back %v, want %v", got, labels)
	}
}
