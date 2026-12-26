package importer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// busyNow says how many imports hold an in-app update, and whether Remove is
// refused for the download.
func busyNow(t *testing.T, s *database.Store, downloadID int64) (updateWaits int, removeWaits bool) {
	t.Helper()
	n, err := jobs.CountRunning(context.Background(), s.Read(), KindImport)
	if err != nil {
		t.Fatal(err)
	}
	running, err := mediafiles.ImportRunning(context.Background(), s.Read(), downloadID)
	if err != nil {
		t.Fatal(err)
	}
	return n, running
}

// importJob gives the download an import Job in state.
func importJob(t *testing.T, s *database.Store, downloadID int64, state string) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM jobs"); err != nil {
			return err
		}
		_, err := database.Insert(tx, "jobs", &domain.Job{Kind: KindImport, Subject: &domain.Subject{Type: "download", ID: downloadID},
			Params: map[string]any{}, Priority: "normal", State: state, MaxAttempts: 5}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A movie import is cut short and its retry does not finish it. Nothing goes
// on with it, so neither an update nor Remove may wait for it.
func TestCutOffImportThatEndsHoldsNothing(t *testing.T) {
	retry := func(im *Importer) func(*testing.T, world) {
		return func(t *testing.T, w world) {
			im.Store = w.s
			if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
				t.Fatal(err)
			}
		}
	}
	reject := func(context.Context, CheckAsk) CheckAnswer { return CheckAnswer{Answer: CheckReject, Reason: "no"} }
	for name, after := range map[string]func(*testing.T, world){
		"refused": func(t *testing.T, w world) {
			heldSQL(t, w, "UPDATE releases SET name = replace(name, '1080p', '2160p')")
			retry(&Importer{})(t, w)
		},
		"turned down by a plugin": retry(&Importer{Check: reject}),
		"title removed": func(t *testing.T, w world) {
			heldSQL(t, w, "UPDATE slots SET state = 'removed', active_download_id = NULL")
		},
		"imported by hand": func(t *testing.T, w world) {
			heldSQL(t, w, "UPDATE slots SET state = 'in_library', active_download_id = NULL")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, _, _ := upgradeWorld(t, properName, properName, oldSameName)
			heldSQL(t, w, "UPDATE slots SET active_download_id = ?", w.dlID)
			importJob(t, w.s, w.dlID, "running")
			cutShort(t, w, "placed")
			if n, running := busyNow(t, w.s, w.dlID); n != 1 || !running {
				t.Fatalf("while it runs: update waits for %d, Remove refused %v", n, running)
			}
			after(t, w)
			importJob(t, w.s, w.dlID, "done")
			if n, running := busyNow(t, w.s, w.dlID); n != 0 || running {
				t.Fatalf("afterwards: update waits for %d, Remove refused %v", n, running)
			}
		})
	}
}

// Between two tries nothing is placed: an update may start, since the import
// goes on after it. Remove still waits, as that would end the retry.
func TestCutOffImportWaitingForItsNextTry(t *testing.T) {
	w, _, _ := upgradeWorld(t, properName, properName, oldSameName)
	heldSQL(t, w, "UPDATE slots SET active_download_id = ?", w.dlID)
	cutShort(t, w, "held")
	importJob(t, w.s, w.dlID, "queued")
	if n, running := busyNow(t, w.s, w.dlID); n != 0 || !running {
		t.Fatalf("importing: update waits for %d, Remove refused %v", n, running)
	}
	heldSQL(t, w, "UPDATE slots SET state = 'needs_a_decision'") // the tries ran out
	importJob(t, w.s, w.dlID, "failed")
	if n, running := busyNow(t, w.s, w.dlID); n != 0 || !running {
		t.Fatalf("gave up: update waits for %d, Remove refused %v", n, running)
	}
	if imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err == nil {
		t.Fatalf("imported without being woken: %+v", imp)
	}
}

// A cut-off import whose card waits for a person. Without an old copy set
// aside the card can be removed like any other, and "Stop looking" always
// frees it, so nobody is left with a download that can't be removed.
func TestCutOffImportOnItsCardCanBeRemoved(t *testing.T) {
	review := func(context.Context, CheckAsk) CheckAnswer { return CheckAnswer{Answer: CheckReview, Reason: "look"} }
	for _, c := range []struct {
		name, then           string
		plugin, aside, waits bool
	}{
		{name: "gave up", then: "needs_a_decision"},
		{name: "gave up, old copy set aside", aside: true, then: "needs_a_decision", waits: true},
		{name: "a plugin holds it", plugin: true},
		{name: "a plugin holds it, old copy set aside", aside: true, plugin: true, waits: true},
		{name: "stopped looking", aside: true, then: "better_wanted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, _, _ := upgradeWorld(t, properName, properName, oldSameName)
			heldSQL(t, w, "UPDATE slots SET active_download_id = ?", w.dlID)
			cutShort(t, w, "held")
			if !c.aside {
				heldSQL(t, w, "UPDATE imports SET result = json_remove(result, '$[0].held_aside')")
			}
			if c.plugin {
				if _, err := (&Importer{Store: w.s, Check: review}).Import(context.Background(), w.dlID, false, domain.System); err != nil {
					t.Fatal(err)
				}
			} else {
				heldSQL(t, w, "UPDATE slots SET state = ?", c.then)
			}
			importJob(t, w.s, w.dlID, "done")
			if n, running := busyNow(t, w.s, w.dlID); n != 0 || running != c.waits {
				t.Fatalf("update waits for %d, Remove refused %v, want %v", n, running, c.waits)
			}
		})
	}
}

// The tries ran out and a person imports the file from its card. The download
// is then settled like any imported one, so Remove does not turn down the
// Release whose file is in the Library.
func TestCutOffImportFinishedFromItsCard(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	sentByHolyArrs(t, w)
	heldSQL(t, w, "UPDATE slots SET active_download_id = ?", w.dlID)
	func() {
		defer func() { _ = recover() }()
		_, _ = (&Importer{Store: w.s, Ops: Ops{Link: func(string, string) error { panic("killed") }}}).Import(ctx, w.dlID, false, domain.System)
		t.Error("no crash")
	}()
	heldSQL(t, w, "UPDATE slots SET state = 'needs_a_decision', last_reason = ?", gaveUpWhy)
	settled := func() bool {
		ok, err := mediafiles.ImportSettled(ctx, w.s.Read(), w.dlID, []int64{w.slotID})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if settled() {
		t.Fatal("settled while the card waits")
	}
	if r, err := (&Importer{Store: w.s}).ImportReviewFile(ctx, w.slotID, w.dlID, false, domain.System); err != nil || r.Outcome != "placed" {
		t.Fatalf("from the card %+v %v", r, err)
	}
	var left int
	if err := w.s.Read().QueryRow("SELECT count(*) FROM imports WHERE state = 'placing'").Scan(&left); err != nil || left != 1 {
		t.Fatalf("%d cut-off imports left, %v", left, err)
	}
	if n, running := busyNow(t, w.s, w.dlID); n != 0 || running || !settled() {
		t.Fatalf("afterwards: update waits for %d, Remove refused %v, settled %v", n, running, settled())
	}
}

// The Slot's own state is not enough to go by: with only the Job left, Remove
// still waits, and an import that finished holds nothing.
func TestRunningJobAloneHoldsBoth(t *testing.T) {
	w := setup(t)
	heldSQL(t, w, "UPDATE slots SET active_download_id = ?", w.dlID)
	if imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err != nil || imp.State != "done" {
		t.Fatalf("import %+v %v", imp, err)
	}
	importJob(t, w.s, w.dlID, "running")
	if n, running := busyNow(t, w.s, w.dlID); n != 1 || !running {
		t.Fatalf("job runs: update waits for %d, Remove refused %v", n, running)
	}
	if _, other := busyNow(t, w.s, w.dlID+1); other {
		t.Fatal("another download is held too")
	}
	importJob(t, w.s, w.dlID, "done")
	if n, running := busyNow(t, w.s, w.dlID); n != 0 || running {
		t.Fatalf("job done: update waits for %d, Remove refused %v", n, running)
	}
}

// An import by hand has no Job, so it is counted while it places the file.
func TestImportByHandIsCountedWhilePlacing(t *testing.T) {
	w := setup(t)
	heldSQL(t, w, "UPDATE slots SET state = 'wanted'")
	during := -1
	im := &Importer{Store: w.s, SavePath: w.dl, Ops: Ops{Link: func(a, b string) error {
		during = ByHandRunning()
		return os.Link(a, b)
	}}}
	res, err := im.ImportByHand(context.Background(), []ByHandItem{{Path: filepath.Join(w.dl, relName+".mkv"), SlotID: w.slotID}}, domain.System)
	if err != nil || len(res) != 1 || res[0].Outcome != "placed" {
		t.Fatalf("by hand %+v %v", res, err)
	}
	if during != 1 || ByHandRunning() != 0 {
		t.Fatalf("counted %d while placing, %d after", during, ByHandRunning())
	}
	// One that waits for a move or a scan to let go of the files counts too.
	unlock := w.s.LockFiles()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = im.ImportByHand(context.Background(), nil, domain.System)
	}()
	for end := time.Now().Add(10 * time.Second); ByHandRunning() == 0 && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if n := ByHandRunning(); n != 1 {
		t.Errorf("counted %d while waiting for the files", n)
	}
	unlock()
	<-done
}

// The same for a season pack: the plugin's answer ends it for each episode.
func TestCutOffPackTurnedDownHoldsNothing(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3}, ep(1), ep(2), ep(3))
	ctx := context.Background()
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE slots SET active_download_id = ? WHERE state = 'downloading'", w.dlID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	crashAt = func(string) error { return errors.New("killed") }
	_, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
	crashAt = nil
	if err == nil {
		t.Fatal("no crash")
	}
	importJob(t, w.s, w.dlID, "running")
	if n, running := busyNow(t, w.s, w.dlID); n != 1 || !running {
		t.Fatalf("while it runs: update waits for %d, Remove refused %v", n, running)
	}
	im := &Importer{Store: w.s, Check: func(context.Context, CheckAsk) CheckAnswer { return CheckAnswer{Answer: CheckReject, Reason: "no"} }}
	if _, err := im.Import(ctx, w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	importJob(t, w.s, w.dlID, "done")
	if n, running := busyNow(t, w.s, w.dlID); n != 0 || running {
		t.Fatalf("afterwards: update waits for %d, Remove refused %v", n, running)
	}
}
