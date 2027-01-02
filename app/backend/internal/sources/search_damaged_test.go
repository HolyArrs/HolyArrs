package sources

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	damagedCopy = "Dune.Part.Two.2024.1080p.WEB-DL.DDP5.1.H.265-OLD"
	asGood2     = "Dune.Part.Two.2024.1080p.WEB-DL.DDP5.1.H.265-INK"
	lessPoints  = "Dune.Part.Two.2024.1080p.WEB-DL.H.265-NIB"
)

// damaged puts the Slot In library, good enough, with a copy on disk that was
// reported damaged, and returns the copy's place.
func damaged(t *testing.T, f fixture) string {
	t.Helper()
	libraryCopy(t, f, "present", false)
	exec(t, f, "UPDATE files SET release_name = ?", damagedCopy)
	mark(t, f, f.slotID)
	var lib, rel string
	if err := f.s.Read().QueryRow("SELECT l.path, f.relative_path FROM files f JOIN versions v ON v.id = f.version_id JOIN library_folders l ON l.id = v.library_folder_id").Scan(&lib, &rel); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(lib, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mark(t *testing.T, f fixture, slotID int64) {
	t.Helper()
	if err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRow("SELECT file_id FROM slots WHERE id = ?", slotID).Scan(&id); err != nil {
			return err
		}
		return mediafiles.MarkDamagedTx(context.Background(), tx, id, time.Now(), domain.System)
	}); err != nil {
		t.Fatal(err)
	}
}

func listed(names ...string) string {
	var items []string
	for i, n := range names {
		items = append(items, item(n, time.Now().Add(-48*time.Hour), 50-i, ""))
	}
	return feedOf(items...)
}

// A copy reported damaged is looked for anew though it is good enough, and only
// a Release at least as good is taken. With none the Slot is back In library.
func TestHandle_DamagedCopy(t *testing.T) {
	for _, tc := range []struct {
		name      string
		offered   []string
		protected bool
		want      string // the Release chosen, "" for none
		skipped   any
	}{
		{"as good", []string{lessPoints, tv720, web1080}, false, web1080, nil},
		{"better", []string{br1080}, false, br1080, nil},
		{"lower", []string{lessPoints, tv720}, false, "", nil},
		{"the damaged one again", []string{damagedCopy}, false, "", nil},
		{"nothing", nil, false, "", nil},
		{"protected since", []string{web1080}, true, "", "the copy in this Slot is protected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lf := &liveFeed{}
			lf.set(listed(tc.offered...))
			f := seed(t, lf.url(t))
			p := damaged(t, f)
			if tc.protected {
				exec(t, f, "UPDATE files SET protected = 1")
			}
			j := searchOnce(t, f, true)
			sl := slotState(t, f)
			if j.Result["skipped"] != tc.skipped {
				t.Fatalf("result %v", j.Result)
			}
			if tc.want == "" && sl.State != mediafiles.SlotInLibrary || tc.want != "" && (sl.State != mediafiles.SlotChosen || relByName(t, f, tc.want).State != "chosen") {
				t.Fatalf("slot %s, result %v", sl.State, j.Result)
			}
			if b, err := os.ReadFile(p); err != nil || string(b) != "old" {
				t.Fatalf("the damaged copy must stay: %q %v", b, err)
			}
		})
	}
}

// When the download that was to replace it fails, the next Release as good is
// tried, and with none left the Slot is back In library.
func TestHandle_DamagedCopyAfterFailedDownload(t *testing.T) {
	lf := &liveFeed{}
	lf.set(listed(web1080, asGood2))
	f := seed(t, lf.url(t))
	damaged(t, f)
	searchOnce(t, f, true)
	slot, reuse := &domain.Subject{Type: "slot", ID: f.slotID}, map[string]any{reuseParam: true}
	fail := func(name string) {
		exec(t, f, "UPDATE releases SET state = 'turned_down' WHERE name = ?", name)
		exec(t, f, "UPDATE slots SET state = 'failed', chosen_release_id = NULL WHERE id = ?", f.slotID)
	}
	fail(web1080)
	j := runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, slot, reuse)
	if slotState(t, f).State != mediafiles.SlotChosen || relByName(t, f, asGood2).State != "chosen" {
		t.Fatalf("second Release: slot %s, result %v", slotState(t, f).State, j.Result)
	}
	fail(asGood2)
	j = runKind(t, f, &Searcher{Store: f.s}, jobs.KindSearchSlot, slot, reuse)
	if slotState(t, f).State != mediafiles.SlotInLibrary {
		t.Fatalf("nothing left: slot %s, result %v", slotState(t, f).State, j.Result)
	}
}

// A search for a damaged copy cut off by a restart goes back In library.
func TestSweepSearching_DamagedCopyBackInLibrary(t *testing.T) {
	lf := &liveFeed{}
	lf.set(feedOf())
	f := seed(t, lf.url(t))
	damaged(t, f)
	exec(t, f, "UPDATE slots SET good_enough = 0")
	if err := mediafiles.MoveSlot(context.Background(), f.s, f.slotID, mediafiles.SlotSearching, searchingDamaged, domain.System); err != nil {
		t.Fatal(err)
	}
	n, err := (&Searcher{Store: f.s}).SweepSearching(context.Background(), -time.Minute)
	if err != nil || n != 1 || slotState(t, f).State != mediafiles.SlotInLibrary {
		t.Fatalf("swept %d, err %v, slot %s", n, err, slotState(t, f).State)
	}
}

// copies makes bringIn's import copy, as between two disks.
var copies bool

// bringIn downloads the chosen Release as one file and imports it. It returns
// the Slots the import asked to search again.
func bringIn(t *testing.T, f fixture, slotID int64, rel domain.Release, file string, also ...int64) (again []int64) {
	t.Helper()
	dl, ctx := t.TempDir(), context.Background()
	if err := os.WriteFile(filepath.Join(dl, file), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := f.s.Write(ctx, func(tx *sql.Tx) error {
		d := &domain.Downloader{Name: "r" + file, Adapter: "rtorrent", Protocol: "torrent", URL: "http://r", Category: "holyarrs", PathMap: []domain.PathMap{}, AfterImport: "leave", State: "ok"}
		if _, err := database.Insert(tx, "downloaders", d, domain.System); err != nil {
			return err
		}
		x := &domain.Download{DownloaderID: d.ID, ReleaseID: &rel.ID, SlotIDs: append([]int64{slotID}, also...), ExternalID: file, Progress: 1, State: "finished",
			FilesSeen: []domain.SeenFile{{Name: file, Size: 3}}, SavePath: dl, StartedBy: domain.System}
		var err error
		if id, err = database.Insert(tx, "downloads", x, domain.System); err != nil {
			return err
		}
		for _, sl := range x.SlotIDs {
			if _, err := tx.Exec("UPDATE slots SET state = 'downloading', active_download_id = ? WHERE id = ?", id, sl); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dl, file), old, old); err != nil {
		t.Fatal(err)
	}
	var ops importer.Ops
	if copies {
		ops.Link = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EXDEV} }
	}
	im := &importer.Importer{Store: f.s, Ops: ops, OnRejected: func(_ context.Context, slotID int64) { again = append(again, slotID) }}
	if _, err := im.Import(ctx, id, false, domain.System); err != nil {
		t.Fatal(err)
	}
	return again
}

func heldCopy(t *testing.T, f fixture, slotID int64) (content string, file mediafiles.File, sl mediafiles.Slot) {
	t.Helper()
	ctx := context.Background()
	if err := database.Get(ctx, f.s.Read(), "slots", slotID, &sl); err != nil {
		t.Fatal(err)
	}
	if err := database.Get(ctx, f.s.Read(), "files", *sl.FileID, &file); err != nil {
		t.Fatal(err)
	}
	lib, err := mediafiles.LibraryPathOfVersion(ctx, f.s.Read(), file.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(lib, filepath.FromSlash(file.RelativePath)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b), file, sl
}

// A download refused by the import leaves the damaged movie in place and the
// next Release as good is tried; its import replaces the movie.
func TestDamagedCopy_MovieReachesTheLibrary(t *testing.T) {
	lf := &liveFeed{}
	lf.set(listed(web1080, asGood2))
	f := seed(t, lf.url(t))
	setSetting(t, f, "import_size_floors", "false")
	damaged(t, f)
	searchOnce(t, f, true)
	// The file is smaller than the name of its Release said.
	again := bringIn(t, f, f.slotID, relByName(t, f, web1080), "Dune.Part.Two.2024.720p.WEB-DL.H.264-QUILL.mkv")
	got, file, sl := heldCopy(t, f, f.slotID)
	if got != "old" || !mediafiles.SlotDamaged(context.Background(), f.s.Read(), f.slotID) || sl.State != mediafiles.SlotInLibrary || len(again) != 1 {
		t.Fatalf("after the refused import: %q, %v, slot %s, searched again %v", got, file.MediaInfo, sl.State, again)
	}
	if j := searchOnce(t, f, false); relByName(t, f, asGood2).State != "chosen" {
		t.Fatalf("the next Release was not tried: %v", j.Result)
	}
	bringIn(t, f, f.slotID, relByName(t, f, asGood2), asGood2+".mkv")
	got, file, sl = heldCopy(t, f, f.slotID)
	if got != "new" || sl.State != mediafiles.SlotInLibrary || mediafiles.SlotDamaged(context.Background(), f.s.Read(), f.slotID) {
		t.Fatalf("after the import: %q, %v, slot %s", got, file.MediaInfo, sl.State)
	}
	// With the new copy in, the Slot is settled as any other.
	if j := searchOnce(t, f, true); j.Result["skipped"] != "slot is in_library" {
		t.Fatalf("searched once more: %v", j.Result)
	}
}

// A damaged file that holds two episodes stays for the second one when a
// Release of the first comes in, and is then replaced for that one too.
func TestDamagedCopy_DoubleEpisode(t *testing.T) {
	const first, second = "Copper.Valley.S01E01.1080p.WEB-DL.H.264-B", "Copper.Valley.S01E02.1080p.WEB-DL.H.264-B"
	w := twelveEpisodes(t, first+"|1200", "")
	w.have(t, 1, asGoodCopy)
	s1, s2 := w.slots["S01E01"], w.slots["S01E02"]
	exec(t, w.fixture, "UPDATE files SET slot_ids = json_array(?, ?) WHERE id = (SELECT file_id FROM slots WHERE id = ?)", s1, s2, s1)
	exec(t, w.fixture, "UPDATE slots SET state = 'in_library', file_id = (SELECT file_id FROM slots WHERE id = ?) WHERE id = ?", s1, s2)
	exec(t, w.fixture, "UPDATE slots SET good_enough = 1 WHERE id IN (?, ?)", s1, s2)
	mark(t, w.fixture, s1)
	byHand := map[string]any{"by_hand": true}
	j := runKind(t, w.fixture, w.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: s1}, byHand)
	if relByName(t, w.fixture, first).State != "chosen" {
		t.Fatalf("first episode: %v", j.Result)
	}
	// Nothing is offered for the second one yet: it keeps the file.
	runKind(t, w.fixture, w.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: s2}, byHand)
	bringIn(t, w.fixture, s1, relByName(t, w.fixture, first), first+".mkv")
	got1, _, _ := heldCopy(t, w.fixture, s1)
	got2, _, sl2 := heldCopy(t, w.fixture, s2)
	if got1 != "new" || got2 != "old S01E01" || sl2.State != mediafiles.SlotInLibrary || !mediafiles.SlotDamaged(context.Background(), w.s.Read(), s2) {
		t.Fatalf("first %q, second %q in %s", got1, got2, sl2.State)
	}
	srv := &tvServer{answer: func(url.Values) []string { return []string{second} }}
	exec(t, w.fixture, "UPDATE sources SET url = ?", srv.start(t))
	j = runKind(t, w.fixture, w.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: s2}, byHand)
	if relByName(t, w.fixture, second).State != "chosen" {
		t.Fatalf("second episode: %v", j.Result)
	}
	bringIn(t, w.fixture, s2, relByName(t, w.fixture, second), second+".mkv")
	if got2, _, _ = heldCopy(t, w.fixture, s2); got2 != "new" {
		t.Fatalf("second %q", got2)
	}
}

// A refused episode is searched again too while its copy is damaged.
func TestDamagedCopy_RefusedEpisodeSearchedAgain(t *testing.T) {
	const name = "Copper.Valley.S01E01.1080p.WEB-DL.H.264-B"
	w := twelveEpisodes(t, name+"|1200", "")
	w.have(t, 1, asGoodCopy)
	s1 := w.slots["S01E01"]
	exec(t, w.fixture, "UPDATE slots SET good_enough = 1 WHERE id = ?", s1)
	mark(t, w.fixture, s1)
	runKind(t, w.fixture, w.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: s1}, map[string]any{"by_hand": true})
	again := bringIn(t, w.fixture, s1, relByName(t, w.fixture, name), "Copper.Valley.S01E01.720p.WEB-DL.H.264-B.mkv")
	if got, _, sl := heldCopy(t, w.fixture, s1); got != "old S01E01" || sl.State != mediafiles.SlotInLibrary || len(again) != 1 {
		t.Fatalf("copy %q, slot %s, searched again %v", got, sl.State, again)
	}
}

// Once the replacement is in, the damaged release offered again is not taken,
// not even for a Slot that still looks for a better one.
func TestDamagedCopy_TurnedDownReleaseStaysOut(t *testing.T) {
	lf := &liveFeed{}
	lf.set(listed(damagedCopy))
	f := seed(t, lf.url(t))
	setSetting(t, f, "import_size_floors", "false")
	searchOnce(t, f, true)
	rel := relByName(t, f, damagedCopy)
	bringIn(t, f, f.slotID, rel, damagedCopy+".mkv")
	if err := (&Searcher{Store: f.s}).TurnDown(context.Background(), rel.ID, "marked failed", domain.System); err != nil {
		t.Fatal(err)
	}
	mark(t, f, f.slotID)
	lf.set(listed(damagedCopy, web1080))
	searchOnce(t, f, true)
	bringIn(t, f, f.slotID, relByName(t, f, web1080), web1080+".mkv")
	lf.set(listed(damagedCopy))
	for _, state := range []mediafiles.SlotState{mediafiles.SlotInLibrary, mediafiles.SlotBetterWanted} {
		exec(t, f, "UPDATE slots SET state = ?, good_enough = ? WHERE id = ?", state, state == mediafiles.SlotInLibrary, f.slotID)
		j := searchOnce(t, f, true)
		if sl := slotState(t, f); sl.State != state || sl.ChosenReleaseID != nil && *sl.ChosenReleaseID == rel.ID {
			t.Errorf("from %s: slot %s, result %v", state, sl.State, j.Result)
		}
	}
}

// A search while the replacement downloads leaves that download alone.
func TestDamagedCopy_SearchWhileItDownloads(t *testing.T) {
	lf := &liveFeed{}
	lf.set(listed(web1080, asGood2))
	f := seed(t, lf.url(t))
	damaged(t, f)
	exec(t, f, "UPDATE slots SET state = 'downloading' WHERE id = ?", f.slotID)
	if j := searchOnce(t, f, true); j.Result["skipped"] != "slot is downloading" || slotState(t, f).State != mediafiles.SlotDownloading {
		t.Fatalf("slot %s, result %v", slotState(t, f).State, j.Result)
	}
}

// One Release of both episodes replaces a damaged file that holds both, and is
// taken once though both are searched.
func TestDamagedCopy_DoubleReplacesDouble(t *testing.T) {
	const both = "Copper.Valley.S01E01E02.1080p.WEB-DL.H.264-B"
	w := twelveEpisodes(t, both+"|2400", "")
	w.have(t, 1, asGoodCopy)
	s1, s2 := w.slots["S01E01"], w.slots["S01E02"]
	exec(t, w.fixture, "UPDATE files SET slot_ids = json_array(?, ?) WHERE id = (SELECT file_id FROM slots WHERE id = ?)", s1, s2, s1)
	exec(t, w.fixture, "UPDATE slots SET state = 'in_library', good_enough = 1, file_id = (SELECT file_id FROM slots WHERE id = ?) WHERE id IN (?, ?)", s1, s1, s2)
	mark(t, w.fixture, s1)
	var chosen []int64
	for _, id := range []int64{s1, s2} {
		j := runKind(t, w.fixture, w.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: id}, map[string]any{"by_hand": true})
		var sl mediafiles.Slot
		if err := database.Get(context.Background(), w.s.Read(), "slots", id, &sl); err != nil {
			t.Fatal(err)
		}
		t.Logf("slot %d: %s, %v", id, sl.State, j.Result)
		if sl.State == mediafiles.SlotChosen {
			chosen = append(chosen, id)
		}
	}
	if len(chosen) != 2 {
		t.Fatalf("the release of both was not chosen: %v", relByName(t, w.fixture, both).Verdict)
	}
	bringIn(t, w.fixture, chosen[0], relByName(t, w.fixture, both), both+".mkv", chosen[1])
	got1, f1, sl1 := heldCopy(t, w.fixture, s1)
	got2, f2, sl2 := heldCopy(t, w.fixture, s2)
	if got1 != "new" || got2 != "new" || f1.ID != f2.ID || sl1.State != mediafiles.SlotInLibrary || sl2.State != mediafiles.SlotInLibrary {
		t.Fatalf("first %q in %s, second %q in %s", got1, sl1.State, got2, sl2.State)
	}
}

// An import that had to copy, not hardlink, stores the size and time of the
// copy, so neither the call nor a rescan takes it for another file.
func TestImportByCopyIsNotTakenForAReplacedFile(t *testing.T) {
	lf := &liveFeed{}
	lf.set(listed(web1080))
	f := seed(t, lf.url(t))
	setSetting(t, f, "import_size_floors", "false")
	searchOnce(t, f, true)
	copies = true
	t.Cleanup(func() { copies = false })
	bringIn(t, f, f.slotID, relByName(t, f, web1080), web1080+".mkv")
	_, file, _ := heldCopy(t, f, f.slotID)
	if file.PlacedBy != "copy" {
		t.Fatalf("placed by %s", file.PlacedBy)
	}
	var down, title int64
	if err := f.s.Read().QueryRow("SELECT i.download_id, v.title_id FROM imports i, versions v WHERE v.id = ? ORDER BY i.id DESC", file.VersionID).Scan(&down, &title); err != nil {
		t.Fatal(err)
	}
	got, err := mediafiles.CopiesOfDownload(context.Background(), f.s.Read(), down, title)
	if err != nil || len(got) != 1 || got[0].File.ID != file.ID {
		t.Fatalf("copies %+v, err %v", got, err)
	}
}

// A release of two episodes is not taken when the copy of one is protected, also
// when that copy was marked before.
func TestDamagedCopy_DoubleProtectedSinceStays(t *testing.T) {
	const both = "Copper.Valley.S01E01E02.1080p.WEB-DL.H.264-B"
	w := twelveEpisodes(t, both+"|2400", "")
	w.have(t, 1, asGoodCopy)
	w.have(t, 2, asGoodCopy)
	s1, s2 := w.slots["S01E01"], w.slots["S01E02"]
	exec(t, w.fixture, "UPDATE slots SET good_enough = 1 WHERE id IN (?, ?)", s1, s2)
	mark(t, w.fixture, s1)
	mark(t, w.fixture, s2)
	protect(t, w.showFix, "S01E02")
	j := runKind(t, w.fixture, w.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: s1}, map[string]any{"by_hand": true})
	if relByName(t, w.fixture, both).State == "chosen" {
		t.Fatalf("chosen over a protected copy: %v", j.Result)
	}
}
