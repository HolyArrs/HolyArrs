package sources

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// restCases are a Slot's Files and where it rests once it stops waiting.
var restCases = []struct {
	name, file string
	good       int
	want       string
}{
	{"no file", "", 0, "wanted"},
	{"good enough", "present", 1, "in_library"},
	{"below good enough", "present", 0, "better_wanted"},
	{"file missing", "missing", 1, "better_wanted"},
}

// holdWithFile holds the Release for the Slots, which share one File when file says so.
func holdWithFile(t *testing.T, f fixture, file string, good int, ids ...int64) (relID int64) {
	t.Helper()
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		r := &domain.Release{SourceID: f.srcID, Name: "Held.Release", LinkRef: "http://x/1", Protocol: "torrent", Flags: []string{}, Parsed: map[string]any{},
			MatchedSlotIDs: ids, Verdict: map[string]any{}, FoundBy: "auto_search", State: "held"}
		_, err := database.Insert(tx, "releases", r, domain.System)
		relID = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		exec(t, f, "UPDATE slots SET state = 'held', held_release_id = ?, file_id = NULL, good_enough = ? WHERE id = ?", relID, good, id)
		if file == "" {
			continue
		}
		exec(t, f, `INSERT OR IGNORE INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, added_at, origin, placed_by, state)
			SELECT '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}', version_id, ?, '2026-01-01T00:00:00Z', 'imported', 'move', ? FROM slots WHERE id = ?`,
			fmt.Sprintf("%d-%s-%d.mkv", ids[0], file, good), file, id)
		exec(t, f, "UPDATE slots SET file_id = (SELECT max(id) FROM files WHERE relative_path = ?) WHERE id = ?", fmt.Sprintf("%d-%s-%d.mkv", ids[0], file, good), id)
	}
	return relID
}

func restedAs(t *testing.T, f fixture, id int64) (st string) {
	t.Helper()
	if err := f.s.Read().QueryRow("SELECT state FROM slots WHERE id = ?", id).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

// Every way a hold ends without a search leaves a good-enough copy resting.
func TestEndedHoldRestsByTheFile(t *testing.T) {
	ends := []struct {
		name string
		end  func(t *testing.T, sr *Searcher, f fixture, relID, slotID int64)
	}{
		{"removed by hand", func(t *testing.T, sr *Searcher, _ fixture, relID, _ int64) {
			if _, err := sr.RemoveHeld(context.Background(), relID, domain.System); err != nil {
				t.Fatal(err)
			}
		}},
		{"source no longer taken", func(_ *testing.T, sr *Searcher, _ fixture, relID, slotID int64) {
			sr.dropHeldNotTaken(context.Background(), slotID, domain.Release{ID: relID}, domain.System)
		}},
		{"stall wait", func(t *testing.T, sr *Searcher, f fixture, relID, slotID int64) {
			exec(t, f, "UPDATE releases SET state = 'judged' WHERE id = ?", relID)
			err := sr.keepLooking(context.Background(), []int64{slotID}, relID, "Held.Release", time.Now().Add(time.Hour), domain.System)
			if err != errKeptLooking {
				t.Fatal(err)
			}
		}},
	}
	for _, end := range ends {
		for _, c := range restCases {
			t.Run(end.name+"/movie/"+c.name, func(t *testing.T) {
				f := seed(t, "http://127.0.0.1:1")
				relID := holdWithFile(t, f, c.file, c.good, f.slotID)
				end.end(t, &Searcher{Store: f.s}, f, relID, f.slotID)
				if got := restedAs(t, f, f.slotID); got != c.want {
					t.Fatalf("%s, want %s", got, c.want)
				}
			})
		}
	}
}

// Episodes that share one File, and album tracks, rest the same way; each
// Slot goes by its own good-enough flag.
func TestEndedHoldRestsEpisodesAndTracks(t *testing.T) {
	show := seedShow(t, "http://127.0.0.1:1", nil)
	artist := seedArtist(t, "http://127.0.0.1:1")
	var track int64
	for _, id := range artist.slots {
		if track == 0 || id < track {
			track = id
		}
	}
	for _, c := range []struct {
		name string
		f    fixture
		ids  []int64
	}{
		{"episodes", show.fixture, []int64{show.slots["S01E01"], show.slots["S01E02"]}},
		{"track", artist.fixture, []int64{track}},
	} {
		for _, rc := range restCases {
			t.Run(c.name+"/"+rc.name, func(t *testing.T) {
				exec(t, c.f, "UPDATE slots SET held_release_id = NULL")
				relID := holdWithFile(t, c.f, rc.file, rc.good, c.ids...)
				if rc.want == "in_library" && len(c.ids) > 1 {
					exec(t, c.f, "UPDATE slots SET good_enough = 0 WHERE id = ?", c.ids[1])
				}
				if _, err := (&Searcher{Store: c.f.s}).RemoveHeld(context.Background(), relID, domain.System); err != nil {
					t.Fatal(err)
				}
				for i, id := range c.ids {
					want := rc.want
					if want == "in_library" && i == 1 {
						want = "better_wanted"
					}
					if got := restedAs(t, c.f, id); got != want {
						t.Fatalf("slot %d: %s, want %s", i, got, want)
					}
				}
			})
		}
	}
}
