package importer

import (
	"context"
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

// While a plugin works, nothing is placed and the Slot keeps downloading.
func TestImportWaitsForPlugin(t *testing.T) {
	w := setup(t)
	im := &Importer{Store: w.s, Check: func(context.Context, CheckAsk) CheckAnswer {
		return CheckAnswer{Answer: CheckWait, Waiting: []string{"enc"}, Reason: "enc: 40%"}
	}}
	_, err := im.Import(context.Background(), w.dlID, false, domain.System)
	var busy *ProcessingError
	if !errors.As(err, &busy) || err.Error() != "processing: enc: 40%" {
		t.Fatalf("err %v", err)
	}
	var sl mediafiles.Slot
	_ = database.Get(context.Background(), w.s.Read(), "slots", w.slotID, &sl)
	if sl.State != mediafiles.SlotDownloading {
		t.Fatalf("slot %s", sl.State)
	}
	if entries, _ := os.ReadDir(w.lib); len(entries) != 0 {
		t.Fatal("placed while waiting")
	}
}

// The replacement is moved into the Library; the download is not touched.
func TestImportUsesReplacement(t *testing.T) {
	w := setup(t)
	out := mediaTemp(t)
	replacementFile := filepath.Join(out, relName+".mkv")
	write(t, replacementFile, 512)
	im := &Importer{Store: w.s, Check: func(context.Context, CheckAsk) CheckAnswer {
		return CheckAnswer{Answer: CheckReplace, Dir: out}
	}}
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Fatalf("import %+v err %v", imp, err)
	}
	files, _ := database.Select[mediafiles.File](context.Background(), w.s.Read(), "files", "")
	if len(files) != 1 || files[0].Size != 512 {
		t.Fatalf("files %+v", files)
	}
	if fi, err := os.Stat(filepath.Join(w.dl, relName+".mkv")); err != nil || fi.Size() != 2048 {
		t.Fatalf("the download changed: %v", err)
	}
	if exists(replacementFile) {
		t.Fatal("the plugin's file was left behind")
	}
	var d domain.Download
	_ = database.Get(context.Background(), w.s.Read(), "downloads", w.dlID, &d)
	if d.SavePath != w.dl {
		t.Fatalf("the stored download now names %q", d.SavePath)
	}
}

// A season or album import reads the download row again: the replacement
// must survive that.
func TestAlbumImportUsesReplacement(t *testing.T) {
	defer func(old bool) { canImportAlbums = old }(canImportAlbums)
	canImportAlbums = true
	names := []string{"01 - Dawn.flac", "02 - Glass River.flac", "03 - Night Train.flac"}
	w := albumSetup(t, 1, names...)
	out := mediaTemp(t)
	for _, n := range names {
		write(t, filepath.Join(out, n), 4096)
	}
	im := &Importer{Store: w.s, Check: func(context.Context, CheckAsk) CheckAnswer {
		return CheckAnswer{Answer: CheckReplace, Dir: out}
	}}
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		fi, err := os.Stat(filepath.Join(w.lib, "Lab Band", "First Light (2020)", n))
		if err != nil || fi.Size() != 4096 {
			t.Fatalf("%s: not the replacement (%v)", n, err)
		}
	}
}

// A replacement may be far smaller than its Release claimed.
func TestClaimCheckSkipsReplacement(t *testing.T) {
	cands := []Candidate{{Path: "a.mkv", Size: 1 << 20}}
	fr := fakeRules{on: true, floors: true}
	if fr.claimMismatch(1<<30, cands) == "" {
		t.Fatal("a tiny original must be refused")
	}
	fr.replaced = true
	if why := fr.claimMismatch(1<<30, cands); why != "" {
		t.Fatal(why)
	}
}

// The import Job asks again as the same try until the plugin is done, and
// says which plugins it was waiting for.
func TestImportJobRunsAgainUntilReplaced(t *testing.T) {
	defer func(old time.Duration) { recheckEvery = old }(recheckEvery)
	recheckEvery = 20 * time.Millisecond
	w := setup(t)
	out := mediaTemp(t)
	write(t, filepath.Join(out, relName+".mkv"), 512)
	var asked [][]string
	im := &Importer{Store: w.s}
	im.Check = func(_ context.Context, a CheckAsk) CheckAnswer {
		asked = append(asked, a.Waiting)
		if len(asked) < 4 {
			return CheckAnswer{Answer: CheckWait, Waiting: []string{"enc"}}
		}
		return CheckAnswer{Answer: CheckReplace, Dir: out}
	}
	q := jobs.New(w.s, jobs.Options{Workers: 1, MaxAttempts: 2, PollInterval: 10 * time.Millisecond})
	q.Handle(KindImport, im.HandleJob)
	ctx := context.Background()
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer q.Stop()
	id, _, err := q.Enqueue(ctx, KindImport, &domain.Subject{Type: "download", ID: w.dlID}, nil, "", domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var j jobs.Job
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if err := database.Get(ctx, w.s.Read(), "jobs", id, &j); err != nil {
			t.Fatal(err)
		}
		if j.State == "done" || j.State == "failed" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("job still %s", j.State)
		}
	}
	if j.State != "done" || j.Attempt != 1 || len(asked) != 4 {
		t.Fatalf("job %s, try %d, asked %d times", j.State, j.Attempt, len(asked))
	}
	if len(asked[0]) != 0 || len(asked[3]) != 1 || asked[3][0] != "enc" {
		t.Fatalf("waiting %v", asked)
	}
}
