package downloads

import (
	"context"
	"fmt"
	"testing"
)

// A Download that ends with no new search leaves a good-enough copy resting,
// each Version of the Title by its own File.
func TestEndedDownloadRestsByTheFile(t *testing.T) {
	cases := []struct {
		name, file string
		good       int
		want       string
	}{
		{"no file", "", 0, "wanted"},
		{"good enough", "present", 1, "in_library"},
		{"below good enough", "present", 0, "better_wanted"},
		{"file missing", "missing", 1, "better_wanted"},
	}
	give := func(t *testing.T, w *world, file string, good int) {
		t.Helper()
		qs := []string{"UPDATE downloaders SET writable = 1", fmt.Sprintf("UPDATE slots SET good_enough = %d WHERE id = %d", good, w.slotID)}
		if file != "" {
			qs = append(qs, fmt.Sprintf(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, added_at, origin, placed_by, state)
				SELECT '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', version_id, 'a.mkv', '2026-01-01T00:00:00Z', 'imported', 'move', '%s' FROM slots WHERE id = %d`, file, w.slotID),
				fmt.Sprintf("UPDATE slots SET file_id = (SELECT max(id) FROM files) WHERE id = %d", w.slotID))
		}
		for _, q := range qs {
			if err := execSQL(w, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range cases {
		for _, choice := range []RemoveChoice{{}, {TurnDown: true}} {
			t.Run(fmt.Sprintf("removed/turn down %v/%s", choice.TurnDown, c.name), func(t *testing.T) {
				w, m := setup(t)
				id := grabbed(t, w, m)
				give(t, w, c.file, c.good)
				if _, err := m.RemoveSaid(context.Background(), id, choice, luis, "luis"); err != nil {
					t.Fatal(err)
				}
				if got := slotState(t, w, w.slotID); got != c.want {
					t.Fatalf("%s, want %s", got, c.want)
				}
			})
		}
		t.Run("moved out/"+c.name, func(t *testing.T) {
			w, m, _ := onEngine(t, "transmission", &seedEngine{jobs: []Job{{ID: hash, Category: "keep", State: StateDownloading, Progress: 0.4}}})
			give(t, w, c.file, c.good)
			missAll(w, m, missedSyncs)
			if got := slotState(t, w, w.slotID); got != c.want {
				t.Fatalf("%s, want %s", got, c.want)
			}
		})
	}
}
