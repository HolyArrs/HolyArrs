package sources

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A leftover file named S01E02 sits in the show's folder: it may be that
// episode (named in another language, or by another numbering). Automatic
// searches and the feed leave S01E02 alone until a person matches or
// dismisses the file; the other episodes are looked for as before.
func TestAutomaticSearchLeavesAnEpisodeALeftoverNames(t *testing.T) {
	f := seedShow(t, "http://127.0.0.1:1/api", nil)
	ctx := context.Background()
	addLeftover := func(dismissed bool) {
		t.Helper()
		reason, release := "name_disagrees", "Copper Valley - S01E02 - Un autre nom 2160p"
		err := f.s.Write(ctx, func(tx *sql.Tx) error {
			_, err := database.Insert(tx, "files", &mediafiles.File{SlotIDs: []int64{}, VersionID: f.verID, RelativePath: "Copper Valley/Season 01/" + release + ".mkv",
				Size: 1 << 30, AddedAt: time.Now().UTC(), Languages: []string{}, MediaInfo: map[string]any{}, ReleaseName: &release, Origin: "found",
				PlacedBy: "none", Role: "main", State: "present", LeftoverReason: &reason, LeftoverDismissed: dismissed}, domain.System)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	addLeftover(false)

	held, err := mediafiles.LeftoverEpisodes(ctx, f.s.Read(), f.verID)
	if err != nil || len(held) != 1 || !held[[2]int{1, 2}] {
		t.Fatalf("leftover episodes %v %v", held, err)
	}

	var ti mediafiles.Title
	var ver mediafiles.Version
	if err := database.Get(ctx, f.s.Read(), "titles", f.titleID, &ti); err != nil {
		t.Fatal(err)
	}
	if err := database.Get(ctx, f.s.Read(), "versions", f.verID, &ver); err != nil {
		t.Fatal(err)
	}
	set, err := (&Searcher{Store: f.s}).loadShow(ctx, ti, ver)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range set.eps {
		if e.sl == nil || e.sl.State != mediafiles.SlotWanted {
			continue
		}
		if want := !(e.ref.Season == 1 && e.ref.Episode == 2); e.kept != want {
			t.Errorf("S%02dE%02d kept %v, want %v", e.ref.Season, e.ref.Episode, e.kept, want)
		}
	}

	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if j.State != "done" {
		t.Fatalf("%s %+v", j.State, j.Error)
	}
	if skipped, _ := j.Result["skipped"].(string); !strings.Contains(skipped, "leftover file in the folder names S01E02") {
		t.Fatalf("result %+v, want skipped for the leftover", j.Result)
	}
	if st := f.state(t, "S01E02"); st != mediafiles.SlotWanted {
		t.Fatalf("S01E02 is %s, want wanted", st)
	}
	var searched sql.NullString
	if err := f.s.Read().QueryRow("SELECT last_searched_at FROM items WHERE id = ?", f.items["S01E02"]).Scan(&searched); err != nil || !searched.Valid {
		t.Fatalf("S01E02 not noted as searched (%v), so the nightly search would take it first every night", err)
	}

	// Dismissed, the file no longer holds the episode back.
	exec(t, f.fixture, "UPDATE files SET leftover_dismissed = 1 WHERE version_id = ?", f.verID)
	if held, _ := mediafiles.LeftoverEpisodes(ctx, f.s.Read(), f.verID); len(held) != 0 {
		t.Fatalf("a dismissed leftover still holds %v", held)
	}
}
