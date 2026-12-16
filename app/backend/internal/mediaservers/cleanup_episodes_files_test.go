package mediaservers

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// realEpisodes is episodeWorld with the episodes' files on disk and the
// Library's own delete, so a test sees what really leaves the disk.
func realEpisodes(t *testing.T, sql ...string) (*world, []int64, *Cleanup, string) {
	t.Helper()
	w, _, ids, c, _ := episodeWorld(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "s"), 0o755); err != nil {
		t.Fatal(err)
	}
	for e := 1; e <= 4; e++ {
		if err := os.WriteFile(filepath.Join(dir, "s", "S1E"+strconv.Itoa(e)+".mkv"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	execAll(t, w, append([]string{"UPDATE library_folders SET path = '" + filepath.ToSlash(dir) + "'"}, sql...)...)
	execAll(t, w, "UPDATE files SET slot_ids = (SELECT json_group_array(id) FROM slots WHERE file_id = files.id)")
	c.RemoveEpisodes = (&library.Service{Store: w.s}).RemoveEpisodes
	return w, ids, c, dir
}

func execAll(t *testing.T, w *world, qs ...string) {
	t.Helper()
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range qs {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func onDisk(t *testing.T, dir string) int {
	t.Helper()
	got, _ := filepath.Glob(filepath.Join(dir, "s", "*.mkv"))
	return len(got)
}

// runDays runs the rules on day 0, 4 and 8 and returns what each run did.
func runDays(t *testing.T, c *Cleanup) []CleanupRunResult {
	t.Helper()
	var out []CleanupRunResult
	for _, d := range []int{0, 4, 8} {
		at := time.Now().AddDate(0, 0, d)
		c.Now = func() time.Time { return at }
		res, err := c.Run(context.Background(), domain.System)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, res)
	}
	return out
}

// Keep the newest 2 of 4 moves the two old files to Recently deleted, keeps
// the newest two and does nothing more on later runs.
func TestCleanupEpisodeFilesLeave(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	runs := runDays(t, c)
	if runs[0].Marked != 2 || runs[1].RemovedEpisodes != 2 || runs[2].Marked != 0 || onDisk(t, dir) != 2 {
		t.Fatalf("runs %+v, %d files left", runs, onDisk(t, dir))
	}
	var keep int
	_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[0]).Scan(&keep)
	if keep != 0 {
		t.Fatal("a deleted episode is still kept up to date")
	}
}

// An episode whose file HolyArrs would keep is left alone with a reason,
// not marked, half deleted and marked again after every wait.
func TestCleanupEpisodeKeptFilesSkipped(t *testing.T) {
	for name, sql := range map[string]string{
		"found on disk": "UPDATE files SET origin = 'found'",
		"look-only":     "UPDATE library_folders SET look_only = 1",
	} {
		t.Run(name, func(t *testing.T) {
			w, ids, c, dir := realEpisodes(t, sql)
			saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
			runs := runDays(t, c)
			if runs[0].Marked != 0 || runs[1].RemovedEpisodes != 0 || runs[2].Marked != 0 || onDisk(t, dir) != 4 {
				t.Fatalf("runs %+v, %d files left", runs, onDisk(t, dir))
			}
			var keep int
			_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[0]).Scan(&keep)
			out, _ := c.Preview(context.Background(), CleanupRule{Name: "p", Kind: "show", AppliesTo: "episodes", Conditions: CleanupConditions{KeepNewest: intp(2)}})
			if keep != 1 || len(out.Matches) != 0 || len(out.Skipped) != 2 || out.Skipped[0].Skip != "file_kept" {
				t.Fatalf("keep %d, preview %+v", keep, out)
			}
		})
	}
}

// Hands-off mode keeps files on disk, so an episode rule picks nothing.
func TestCleanupEpisodeHandsOffSkips(t *testing.T) {
	w, _, c, dir := realEpisodes(t)
	if err := parts.SetHandsOff(context.Background(), w.s, nil, true, domain.System); err != nil {
		t.Fatal(err)
	}
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 0, Conditions: CleanupConditions{KeepNewest: intp(1)}})
	runs := runDays(t, c)
	out, _ := c.Preview(context.Background(), CleanupRule{Name: "p", Kind: "show", AppliesTo: "episodes", Conditions: CleanupConditions{KeepNewest: intp(1)}})
	if runs[0].Marked != 0 || onDisk(t, dir) != 4 || len(out.Skipped) != 3 || out.Skipped[0].Skip != "hands_off" {
		t.Fatalf("runs %+v, preview %+v", runs, out)
	}
}

// One file holds S01E02 and S01E03 and Keep the newest 2 keeps E03: E02
// stays with its file, E01 goes.
func TestCleanupEpisodeSharedFileStays(t *testing.T) {
	w, ids, c, dir := realEpisodes(t)
	execAll(t, w, "UPDATE slots SET file_id = (SELECT file_id FROM slots WHERE item_id = "+strconv.FormatInt(ids[1], 10)+") WHERE item_id = "+strconv.FormatInt(ids[2], 10),
		"UPDATE files SET slot_ids = (SELECT json_group_array(id) FROM slots WHERE file_id = files.id)")
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 3, Conditions: CleanupConditions{KeepNewest: intp(2)}})
	runs := runDays(t, c)
	if runs[0].Marked != 1 || runs[1].RemovedEpisodes != 1 || runs[2].Marked != 0 || onDisk(t, dir) != 3 {
		t.Fatalf("runs %+v, %d files left", runs, onDisk(t, dir))
	}
	var keep int
	_ = w.s.Read().QueryRow("SELECT keep_up_to_date FROM items WHERE id = ?", ids[1]).Scan(&keep)
	if keep != 1 {
		t.Fatal("the episode sharing a kept file lost keep up to date")
	}
}

// A show whose due episodes are past the run's size limit goes in parts,
// and does not hold back the shows after it.
func TestCleanupEpisodeBigShowInParts(t *testing.T) {
	w, _, ids, c, calls := episodeWorld(t)
	execAll(t, w, "UPDATE files SET size = 214748364800") // 200 GiB each
	saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 0, Conditions: CleanupConditions{KeepNewest: intp(1)}})
	res, err := c.Run(context.Background(), domain.System)
	if err != nil || res.RemovedEpisodes != 2 || len(*calls) != 1 || len((*calls)[0].ids) != 2 || (*calls)[0].ids[0] != ids[0] {
		t.Fatalf("first run %+v %v, calls %+v", res, err, *calls)
	}
	if res, _ = c.Run(context.Background(), domain.System); res.RemovedEpisodes != 1 {
		t.Fatalf("second run %+v", res)
	}
}

// Pausing an episode rule from a screen that does not send applies_to
// keeps it an episode rule.
func TestCleanupEpisodeRuleEditKeepsScope(t *testing.T) {
	w, _, _, c, _ := episodeWorld(t)
	r := saveRule(t, w, CleanupRule{Kind: "show", AppliesTo: "episodes", GraceDays: 7, Conditions: CleanupConditions{KeepNewest: intp(5)}})
	rec := cleanupMux(w, c)(nil, "PUT", "/api/v1/library/cleanup-rules/"+strconv.FormatInt(r.ID, 10),
		`{"name":"rule","kind":"show","library_folder_id":null,"conditions":{"keep_newest":5},"grace_days":7,"never_add":false,"plex_label":false,"state":"off"}`)
	got, _ := getCleanupRule(context.Background(), w.s.Read(), r.ID)
	if rec.Code != 200 || got.AppliesTo != "episodes" || got.Conditions.KeepNewest == nil || got.State != "off" {
		t.Fatalf("%d %s: %+v", rec.Code, rec.Body, got)
	}
}
