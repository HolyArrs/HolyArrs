package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// earlyDownload makes the lab download a torrent of four episodes qBittorrent
// is still fetching: progress[n] is episode n's file progress, and the whole
// download is not finished.
func earlyDownload(t *testing.T, w showWorld, state string, progress map[int]float64) {
	t.Helper()
	var seen []domain.SeenFile
	for n := 1; n <= 4; n++ {
		seen = append(seen, domain.SeenFile{Name: packName + "/" + ep(n), Size: 2048, Progress: progress[n], Priority: 1})
	}
	a, _ := json.Marshal(seen)
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		// A download that finishes now; the imports before ran while it came.
		var done any
		if state == "finished" {
			done = time.Now().UTC().Format(time.RFC3339Nano)
		}
		_, err := tx.Exec("UPDATE downloads SET files_seen = ?, state = ?, progress = 0.5, finished_at = ? WHERE id = ?", string(a), state, done, w.dlID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// isPlaced says a Slot got its file from an import (a Slot kept up to date
// below the good-enough mark is then better_wanted, not in_library).
func isPlaced(sl mediafiles.Slot) bool {
	return sl.FileID != nil && (sl.State == mediafiles.SlotInLibrary || sl.State == mediafiles.SlotBetterWanted)
}

func importCount(t *testing.T, w showWorld) (n int) {
	t.Helper()
	if err := w.s.Read().QueryRow("SELECT COUNT(*) FROM imports WHERE download_id = ?", w.dlID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEarlyImportPlacesOnlyTheFinishedEpisodes(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1, 2: 0.4, 3: 1, 4: 0})
	var again []int64
	im := &Importer{Store: w.s, OnRejected: func(_ context.Context, id int64) { again = append(again, id) }}
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Fatalf("import %+v %v", imp, err)
	}
	for _, n := range []int{1, 3} {
		if sl := w.slot(t, n); !isPlaced(sl) {
			t.Fatalf("E%d not placed: %+v", n, sl)
		}
	}
	for _, n := range []int{2, 4} {
		if sl := w.slot(t, n); sl.State != mediafiles.SlotDownloading || sl.FileID != nil {
			t.Fatalf("E%d should still download: %+v", n, sl)
		}
	}
	var state string
	_ = w.s.Read().QueryRow("SELECT state FROM downloads WHERE id = ?", w.dlID).Scan(&state)
	if state != "downloading" || w.release(t).State == "turned_down" || len(again) != 0 {
		t.Fatalf("download %s, release %s, searched again %v", state, w.release(t).State, again)
	}
}

func TestEarlyImportWaitsWhenNoEpisodeIsFinished(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 0.9, 2: 0.4})
	_, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
	if !errors.Is(err, ErrPackWaiting) {
		t.Fatalf("err %v", err)
	}
	if n := importCount(t, w); n != 0 {
		t.Fatalf("%d imports written for nothing", n)
	}
	for n := 1; n <= 4; n++ {
		if sl := w.slot(t, n); sl.State != mediafiles.SlotDownloading {
			t.Fatalf("E%d: %+v", n, sl)
		}
	}
}

func TestEarlyImportNeverPlacesAnEpisodeTwice(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1})
	cleared := 0
	im := &Importer{Store: w.s, OnImported: func(context.Context, int64) { cleared++ }}
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	first := *w.slot(t, 1).FileID
	// The same files again: E01 is placed, the rest still comes.
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); !errors.Is(err, ErrPackWaiting) {
		t.Fatalf("second import: %v", err)
	}
	// E02 finishes: only E02 is placed.
	earlyDownload(t, w, "downloading", map[int]float64{1: 1, 2: 1})
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if got := *w.slot(t, 1).FileID; got != first {
		t.Fatalf("E01 placed again: file %d then %d", first, got)
	}
	if sl := w.slot(t, 2); !isPlaced(sl) {
		t.Fatalf("E02: %+v", sl)
	}
	// The whole torrent ends: the last two are placed, the first two stay.
	earlyDownload(t, w, "finished", map[int]float64{1: 1, 2: 1, 3: 1, 4: 1})
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Fatalf("final import %+v %v", imp, err)
	}
	for n := 1; n <= 4; n++ {
		if sl := w.slot(t, n); !isPlaced(sl) {
			t.Fatalf("E%d: %+v", n, sl)
		}
	}
	if got := *w.slot(t, 1).FileID; got != first {
		t.Fatalf("E01 placed again by the final import: file %d then %d", first, got)
	}
	// Asked again once everything is in: nothing to do, and no failure.
	cleared = 0
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); !errors.Is(err, ErrAllImported) {
		t.Fatalf("import with nothing left: %v", err)
	}
	if cleared != 1 {
		t.Fatalf("after-import hook ran %d times", cleared)
	}
}

func TestEarlyImportAfterEverySlotIsPlacedJustWaits(t *testing.T) {
	w := showSetup(t, []int{1, 2}, ep(1), ep(2))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1, 2: 1, 3: 1, 4: 1})
	im := &Importer{Store: w.s}
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	// Both Slots are in the Library while the client still says downloading:
	// asking again waits, it is no failure.
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); !errors.Is(err, ErrPackWaiting) {
		t.Fatalf("err %v", err)
	}
}

func TestEarlyImportWaitsForAPluginCheck(t *testing.T) {
	for name, on := range map[string]func() bool{"unknown": nil, "a plugin looks": func() bool { return true }} {
		t.Run(name, func(t *testing.T) {
			w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
			earlyDownload(t, w, "downloading", map[int]float64{1: 1})
			im := &Importer{Store: w.s, Check: func(context.Context, CheckAsk) CheckAnswer { return CheckAnswer{Answer: CheckReject} }, CheckOn: on}
			if _, err := im.Import(context.Background(), w.dlID, false, domain.System); !errors.Is(err, ErrPackWaiting) {
				t.Fatalf("err %v", err)
			}
			if sl := w.slot(t, 1); sl.State != mediafiles.SlotDownloading || sl.FileID != nil {
				t.Fatalf("E01: %+v", sl)
			}
		})
	}
}

// The app always wires a check, which passes when no plugin checks imports:
// then nothing waits for one.
func TestEarlyImportGoesOnWhenNoPluginLooks(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1})
	asked := 0
	im := &Importer{Store: w.s, CheckOn: func() bool { return false },
		Check: func(context.Context, CheckAsk) CheckAnswer { asked++; return CheckAnswer{Answer: CheckPass} }}
	if imp, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil || imp.State != "done" {
		t.Fatalf("import %+v %v", imp, err)
	}
	if sl := w.slot(t, 1); !isPlaced(sl) || asked != 0 {
		t.Fatalf("E01 %+v, check asked %d times", sl, asked)
	}
	if sl := w.slot(t, 2); sl.State != mediafiles.SlotDownloading {
		t.Fatalf("E02: %+v", sl)
	}
}

// qBittorrent keeps the torrent in its folder for incomplete torrents until
// it is done: a finished episode is not in the save folder yet, so it waits.
func TestEarlyImportWaitsForFilesStillInTheTempFolder(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1})
	if err := os.Rename(filepath.Join(w.dl, packName), filepath.Join(t.TempDir(), packName)); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); !errors.Is(err, ErrPackWaiting) {
		t.Fatalf("err %v", err)
	}
	if sl := w.slot(t, 1); sl.State != mediafiles.SlotDownloading || sl.FileID != nil || importCount(t, w) != 0 {
		t.Fatalf("E01 %+v, %d imports", sl, importCount(t, w))
	}
}

func TestEarlyImportOffWithTheSetting(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1})
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES ('links', ?, 'false', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')", SettingPackEpisodes)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
	if err == nil || !strings.Contains(err.Error(), "is downloading, not finished") {
		t.Fatalf("err %v", err)
	}
	if sl := w.slot(t, 1); sl.State != mediafiles.SlotDownloading || sl.FileID != nil {
		t.Fatalf("E01: %+v", sl)
	}
}

// A stalled torrent's Slots are stalled: nothing is placed, and asking is
// no failure.
func TestEarlyImportOfAStalledPackWaits(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "stalled", map[int]float64{1: 1})
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE slots SET state = 'stalled' WHERE active_download_id = ?", w.dlID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); !errors.Is(err, ErrPackWaiting) {
		t.Fatalf("err %v", err)
	}
}

// The import asked for when the torrent finished is dropped while an early
// import still runs; if that one read the download before it finished, the
// rest of the Slots are queued again by the stranded-imports pass.
func TestEarlyImportLeftoversAreQueuedAgain(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1})
	im := &Importer{Store: w.s}
	if _, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	earlyDownload(t, w, "finished", map[int]float64{1: 1, 2: 1, 3: 1, 4: 1})
	var queued []int64
	if _, err := im.RequeueStranded(context.Background(), func(_ context.Context, id int64) { queued = append(queued, id) }); err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 || queued[0] != w.dlID {
		t.Fatalf("queued %v", queued)
	}
	if imp, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil || imp.State != "done" {
		t.Fatalf("final import %+v %v", imp, err)
	}
	for n := 1; n <= 4; n++ {
		if sl := w.slot(t, n); !isPlaced(sl) {
			t.Fatalf("E%d: %+v", n, sl)
		}
	}
	queued = nil
	if _, err := im.RequeueStranded(context.Background(), func(_ context.Context, id int64) { queued = append(queued, id) }); err != nil || len(queued) != 0 {
		t.Fatalf("queued again %v %v", queued, err)
	}
}

// A pack placed whole once it finished had no early import: asking again
// fails as it always did, and the after-import step does not run again.
func TestWholeImportedPackIsNoEarlyImport(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE downloads SET finished_at = ? WHERE id = ?", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), w.dlID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	cleared := 0
	im := &Importer{Store: w.s, OnImported: func(context.Context, int64) { cleared++ }}
	if imp, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil || imp.State != "done" {
		t.Fatalf("import %+v %v", imp, err)
	}
	cleared = 0
	_, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err == nil || errors.Is(err, ErrAllImported) || cleared != 0 {
		t.Fatalf("err %v, after-import ran %d times", err, cleared)
	}
}

func TestDownloadingAnotherClientsPackIsNotImportedEarly(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3, 4}, ep(1), ep(2), ep(3), ep(4))
	earlyDownload(t, w, "downloading", map[int]float64{1: 1})
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE downloaders SET adapter = 'deluge'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System); err == nil || errors.Is(err, ErrPackWaiting) {
		t.Fatalf("err %v", err)
	}
}
