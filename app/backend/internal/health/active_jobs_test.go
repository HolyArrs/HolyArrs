package health

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A running or waiting search names its show and season; once the show is
// deleted the Job is still listed, without a name. The waiting count goes past
// the end of the list.
func TestActiveJobsNameTheirTitle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, s, q := setup(t)
	title := mediafiles.Title{Kind: "show", Name: "Low Tide", SortName: "low tide", Aliases: []string{}, SourceIDs: map[string]string{}, MetadataSource: "local",
		NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", WhyAdded: "by_hand", Artwork: []string{}, State: "active", Status: "released", MusicTypes: []string{}}
	season := database.Subject{Type: "part"}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := database.Insert(tx, "titles", &title, database.System); err != nil {
			return err
		}
		return tx.QueryRow(`INSERT INTO parts (created_at, created_by, updated_at, updated_by, title_id, kind, name, number)
			VALUES ('2026-10-01T00:00:00Z', '{}', '2026-10-01T00:00:00Z', '{}', ?, 'season', '', 2) RETURNING id`, title.ID).Scan(&season.ID)
	}); err != nil {
		t.Fatal(err)
	}
	add := func(kind string, sub *database.Subject) int64 {
		t.Helper()
		id, _, err := q.EnqueueAt(ctx, kind, sub, nil, "", database.System, time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	running := add("search_season", &season)
	execSQL(t, s, "UPDATE jobs SET state = 'running' WHERE id = ?", running)
	add("search_season", &season)
	add("feed_check", nil)
	type answer struct {
		Jobs    []ActiveJob `json:"jobs"`
		Waiting int         `json:"waiting"`
	}
	read := func() answer {
		t.Helper()
		var got answer
		if err := json.Unmarshal(do(t, "GET", srv.URL+"/api/v1/jobs/active", "", 200), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := read()
	if len(got.Jobs) != 3 || got.Waiting != 2 {
		t.Fatalf("active jobs: %+v", got)
	}
	for _, j := range got.Jobs {
		if j.Kind == "search_season" && (j.TitleName != "Low Tide" || j.Episode != "S02" || j.Album != "") {
			t.Errorf("the %s search: %+v", j.State, j)
		}
		if j.Kind == "feed_check" && j.TitleName != "" {
			t.Errorf("a Job about no Title: %+v", j)
		}
	}

	execSQL(t, s, "DELETE FROM titles WHERE id = ?", title.ID)
	for range 60 {
		add("feed_check", nil)
	}
	got = read()
	if len(got.Jobs) != 50 || got.Waiting != 62 {
		t.Fatalf("%d jobs listed, %d waiting", len(got.Jobs), got.Waiting)
	}
	if j := got.Jobs[0]; j.ID != running || j.TitleName != "" || j.Episode != "" || j.Label != "search season" {
		t.Errorf("after the show is deleted: %+v", j)
	}
}

// The list follows the queue: what may run now by priority, then what waits for
// its time.
func TestActiveJobsInTheOrderTheyRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, s, q := setup(t)
	var want []int64
	for i, j := range []struct {
		priority string
		in       time.Duration
	}{{"now", -time.Minute}, {"normal", -time.Hour}, {"idle", -3 * time.Hour}, {"idle", -2 * time.Hour}, {"idle", time.Hour}, {"now", 2 * time.Hour}} {
		id, _, err := q.EnqueueAt(ctx, "feed_check", &database.Subject{Type: "test", ID: int64(i)}, nil, "", database.System, time.Now().Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		execSQL(t, s, "UPDATE jobs SET priority = ?, run_after = ? WHERE id = ?", j.priority, database.FormatTime(time.Now().Add(j.in)), id)
		want = append(want, id)
	}
	var got struct {
		Jobs []ActiveJob `json:"jobs"`
	}
	if err := json.Unmarshal(do(t, "GET", srv.URL+"/api/v1/jobs/active", "", 200), &got); err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for _, j := range got.Jobs {
		ids = append(ids, j.ID)
	}
	if !slices.Equal(ids, want) {
		t.Errorf("listed %v, want %v", ids, want)
	}
}
