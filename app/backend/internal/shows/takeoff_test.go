package shows

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	takeOne = "Copper.Valley.S01E01.1080p.WEB.mkv"
	takeTwo = "Copper.Valley.S01E02.1080p.WEB.mkv"
)

// fileOn is the id of the file an episode's Slot of the main Version holds,
// 0 for none.
func fileOn(t *testing.T, svc *Service, slot int64) int64 {
	t.Helper()
	var id int64
	if err := svc.Store.Read().QueryRow("SELECT coalesce(file_id, 0) FROM slots WHERE id = ?", slot).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func takeOff(t *testing.T, svc *Service, id int64, files ...int64) {
	t.Helper()
	if n, err := svc.UnmatchLeftovers(context.Background(), id, files, domain.System); err != nil || n != len(files) {
		t.Fatalf("take off %d %v", n, err)
	}
}

// rescanBoth runs the title rescan and the whole rescan: they read the
// folder by different paths.
func rescanBoth(t *testing.T, svc *Service, id int64) {
	t.Helper()
	if _, err := svc.RescanTitle(context.Background(), id, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Rescan(context.Background(), domain.System); err != nil {
		t.Fatal(err)
	}
}

func matchTo(t *testing.T, svc *Service, id int64, items ...library.LeftoverMatch) {
	t.Helper()
	out, err := svc.MatchLeftovers(context.Background(), id, items, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range out {
		if !o.Linked {
			t.Fatalf("not linked %+v", out)
		}
	}
}

// A file holding two episodes comes off both, and a rescan leaves it off.
func TestTakeOffTwoEpisodeFile(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	lf := addShowFolder(t, s)
	tmdb.set(copperShow(1, 2), "tmdb:700", "tvdb:701")
	name := "Copper.Valley.S01E01E02.1080p.WEB.mkv"
	writeFile(t, filepath.Join(lf.Path, "Copper Valley (2020)", name), strings.Repeat("x", 100))
	res, err := svc.Adopt(context.Background(), lf.ID, []library.AdoptChoice{{Folder: "Copper Valley (2020)", ID: "tmdb:700"}}, domain.System)
	if err != nil || res[0].Episodes != 2 {
		t.Fatalf("adopt %+v %v", res, err)
	}
	id := res[0].TitleID
	eps := episodes(t, s, id)
	fid := fileOn(t, svc, eps["S01E01"].SlotID)
	before := snapshot(t, lf.Path)

	takeOff(t, svc, id, fid)
	rescanBoth(t, svc, id)
	if f := filled(t, s, id); f["S01E01"] || f["S01E02"] {
		t.Fatalf("still filled %v", f)
	}
	if l := leftovers(t, svc, id)[name]; l.FileID != fid || l.Reason != "unmatched" {
		t.Fatalf("leftover %+v", l)
	}
	if !reflect.DeepEqual(snapshot(t, lf.Path), before) {
		t.Fatal("the disk changed")
	}
	var why string
	if err := s.Read().QueryRow("SELECT coalesce(last_reason, '') FROM slots WHERE id = ?", eps["S01E01"].SlotID).Scan(&why); err != nil || why != "file taken off by hand" {
		t.Fatalf("reason %q %v", why, err)
	}
	matchTo(t, svc, id, library.LeftoverMatch{FileID: fid, EpisodeIDs: []int64{eps["S01E02"].ItemID}})
	rescanBoth(t, svc, id)
	if f := filled(t, s, id); f["S01E01"] || !f["S01E02"] {
		t.Fatalf("matched again %v", f)
	}
}

// Two files on each other's episode: both come off, stay off over a rescan,
// and are matched crosswise.
func TestTakeOffSwapsTwoFiles(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	lf := addShowFolder(t, s)
	id := adoptCopper(t, svc, tmdb, lf)
	eps := episodes(t, s, id)
	one, two := eps["S01E01"], eps["S01E02"]
	a, b := fileOn(t, svc, one.SlotID), fileOn(t, svc, two.SlotID)

	takeOff(t, svc, id, a, b)
	rescanBoth(t, svc, id)
	if fileOn(t, svc, one.SlotID) != 0 || fileOn(t, svc, two.SlotID) != 0 {
		t.Fatal("a rescan put a file back")
	}
	matchTo(t, svc, id, library.LeftoverMatch{FileID: a, EpisodeIDs: []int64{two.ItemID}}, library.LeftoverMatch{FileID: b, EpisodeIDs: []int64{one.ItemID}})
	rescanBoth(t, svc, id)
	if fileOn(t, svc, one.SlotID) != b || fileOn(t, svc, two.SlotID) != a {
		t.Fatal("the swap did not last")
	}
}

// Another file for the freed episode is linked by a rescan, though the one
// taken off is bigger.
func TestTakeOffLetsAnotherFileIn(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	lf := addShowFolder(t, s)
	id := adoptCopper(t, svc, tmdb, lf)
	slot := episodes(t, s, id)["S01E01"].SlotID
	old := fileOn(t, svc, slot)
	takeOff(t, svc, id, old)
	writeFile(t, filepath.Join(lf.Path, "Copper Valley (2020)", "Season 1", "Copper.Valley.S01E01.720p.WEB.mkv"), "y")
	rescanBoth(t, svc, id)
	if got := fileOn(t, svc, slot); got == 0 || got == old {
		t.Fatalf("episode holds %d, taken off %d", got, old)
	}
	if l := leftovers(t, svc, id)[takeOne]; l.FileID != old || l.Reason != "unmatched" {
		t.Fatalf("leftover %+v", l)
	}
}

// A protected copy comes off like any other and stays protected.
func TestTakeOffProtectedCopy(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	id := adoptCopper(t, svc, tmdb, lf)
	slot := episodes(t, s, id)["S01E02"].SlotID
	fid := fileOn(t, svc, slot)
	if err := s.Write(ctx, execTx("UPDATE files SET protected = 1 WHERE id = ?", fid)); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, lf.Path)
	takeOff(t, svc, id, fid)
	rescanBoth(t, svc, id)
	var protected bool
	if err := s.Read().QueryRow("SELECT protected FROM files WHERE id = ?", fid).Scan(&protected); err != nil || !protected {
		t.Fatalf("protected %v %v", protected, err)
	}
	if fileOn(t, svc, slot) != 0 || leftovers(t, svc, id)[takeTwo].FileID != fid {
		t.Fatal("the protected copy is not a leftover")
	}
	if !reflect.DeepEqual(snapshot(t, lf.Path), before) {
		t.Fatal("the disk changed")
	}
}

// In a Look-only folder taking off, rescanning and matching write nothing.
func TestTakeOffLookOnly(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	id := adoptCopper(t, svc, tmdb, lf)
	if err := s.Write(ctx, execTx("UPDATE library_folders SET look_only = 1 WHERE id = ?", lf.ID)); err != nil {
		t.Fatal(err)
	}
	ep := episodes(t, s, id)["S01E01"]
	fid := fileOn(t, svc, ep.SlotID)
	before := snapshot(t, lf.Path)
	takeOff(t, svc, id, fid)
	rescanBoth(t, svc, id)
	if fileOn(t, svc, ep.SlotID) != 0 {
		t.Fatal("a rescan put the file back")
	}
	matchTo(t, svc, id, library.LeftoverMatch{FileID: fid, EpisodeIDs: []int64{ep.ItemID}})
	if !reflect.DeepEqual(snapshot(t, lf.Path), before) {
		t.Fatal("a Look-only folder was written")
	}
}

// Taking off one Version's file leaves the other Version's copy in place.
func TestTakeOffOneOfSeveralVersions(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	id := adoptCopper(t, svc, tmdb, lf)
	v, err := library.AddVersion(ctx, s, id, library.VersionInput{Label: "4K", LibraryFolderID: lf.ID}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(lf.Path, v.FolderName, "Season 1", "Copper.Valley.S01E01.2160p.WEB.mkv"), "k")
	rescanBoth(t, svc, id)
	ep := episodes(t, s, id)["S01E01"]
	var other, otherFile int64
	if err := s.Read().QueryRow("SELECT id, coalesce(file_id, 0) FROM slots WHERE version_id = ? AND item_id = ?", v.ID, ep.ItemID).Scan(&other, &otherFile); err != nil || otherFile == 0 {
		t.Fatalf("the 4K copy %d %v", otherFile, err)
	}
	var main int64
	if err := s.Read().QueryRow("SELECT id FROM slots WHERE version_id != ? AND item_id = ?", v.ID, ep.ItemID).Scan(&main); err != nil {
		t.Fatal(err)
	}
	takeOff(t, svc, id, fileOn(t, svc, main))
	rescanBoth(t, svc, id)
	if fileOn(t, svc, main) != 0 || fileOn(t, svc, other) != otherFile {
		t.Fatalf("main %d, 4K %d want %d", fileOn(t, svc, main), fileOn(t, svc, other), otherFile)
	}
}

// While a download for one of its episodes is on its way (an upgrade), a
// file stays on them; once it is over, it comes off.
func TestTakeOffRefusedDuringUpgrade(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	tmdb.set(copperShow(1, 2), "tmdb:700", "tvdb:701")
	writeFile(t, filepath.Join(lf.Path, "Copper Valley (2020)", "Copper.Valley.S01E01E02.1080p.WEB.mkv"), strings.Repeat("x", 100))
	res, err := svc.Adopt(ctx, lf.ID, []library.AdoptChoice{{Folder: "Copper Valley (2020)", ID: "tmdb:700"}}, domain.System)
	if err != nil || res[0].Episodes != 2 {
		t.Fatalf("adopt %+v %v", res, err)
	}
	id := res[0].TitleID
	eps := episodes(t, s, id)
	fid := fileOn(t, svc, eps["S01E01"].SlotID)
	running := false
	svc.DownloadRunning = func(*sql.Tx, int64) (bool, error) { return running, nil }
	var dlID int64
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		dr := &domain.Downloader{Name: "Lab", Adapter: "qbittorrent", Protocol: "torrent", URL: "http://127.0.0.1:1", Category: "holyarrs", Priority: 1,
			PathMap: []domain.PathMap{}, AfterImport: "leave", State: "ok"}
		if _, err := database.Insert(tx, "downloaders", dr, domain.System); err != nil {
			return err
		}
		d := &domain.Download{DownloaderID: dr.ID, SlotIDs: []int64{eps["S01E02"].SlotID}, ExternalID: "x", State: "downloading", FilesSeen: []domain.SeenFile{}, StartedBy: domain.System}
		_, err := database.Insert(tx, "downloads", d, domain.System)
		dlID = d.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Only the second episode's Slot is busy.
	set := func(state string, download any) {
		t.Helper()
		if err := s.Write(ctx, execTx("UPDATE slots SET state = ?, active_download_id = ? WHERE id = ?", state, download, eps["S01E02"].SlotID)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		state    string
		download any
		running  bool
	}{
		{"chosen", nil, false},
		{"downloading", dlID, true},
		{"stalled", dlID, true},
		{"importing", dlID, false},
		{"needs_a_decision", dlID, false},
		{"searching", dlID, true},
	} {
		set(c.state, c.download)
		running = c.running
		if n, err := svc.UnmatchLeftovers(ctx, id, []int64{fid}, domain.System); err != nil || n != 0 {
			t.Fatalf("%s: took off %d %v", c.state, n, err)
		}
		if fileOn(t, svc, eps["S01E01"].SlotID) != fid || fileOn(t, svc, eps["S01E02"].SlotID) != fid {
			t.Fatalf("%s: a Slot was emptied", c.state)
		}
	}
	set("better_wanted", dlID)
	running = false
	takeOff(t, svc, id, fid)
}

// A file a person took off still holds the episode its name gives from
// automatic search, until it is left alone.
func TestTakeOffHoldsNamedEpisodeUntilLeftAlone(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	id := adoptCopper(t, svc, tmdb, lf)
	ep := episodes(t, s, id)["S01E01"]
	fid := fileOn(t, svc, ep.SlotID)
	takeOff(t, svc, id, fid)
	var ver int64
	if err := s.Read().QueryRow("SELECT version_id FROM slots WHERE id = ?", ep.SlotID).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	items, err := database.Select[mediafiles.Item](ctx, s.Read(), "items", "title_id = ? AND kind = 'episode'", id)
	if err != nil {
		t.Fatal(err)
	}
	holds := func() bool {
		t.Helper()
		got, err := mediafiles.LeftoverEpisodes(ctx, s.Read(), ver, "", func() ([]mediafiles.EpisodeRef, error) {
			var refs []mediafiles.EpisodeRef
			for _, it := range items {
				refs = append(refs, mediafiles.RefOf(it))
			}
			return refs, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got[ep.ItemID]
	}
	if !holds() {
		t.Fatal("the taken-off file does not hold its episode")
	}
	if err := svc.DismissLeftover(ctx, id, fid, true); err != nil {
		t.Fatal(err)
	}
	if holds() {
		t.Fatal("a file left alone still holds its episode")
	}
}
