package shows

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A file a changed match moves to another episode dates that episode, and
// leaves the one it filled with no first arrival: neither it nor a copy that
// episode had under the old show makes a later file of it look old on Home's
// Just arrived.
func TestChangeShowMatchMovesFirstArrival(t *testing.T) {
	svc, s, tmdb, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	sh := labShow("tmdb", "100")
	sh.Episodes[2].AltSeason, sh.Episodes[2].AltEpisode = 2, 1 // S01E02, named S02E01 by releases
	sh.Episodes = sh.Episodes[:3]
	tmdb.set(sh, "tmdb:100")
	writeFile(t, filepath.Join(lf.Path, "Lab Show (2025)", "Lab.Show.S02E01.720p.mkv"), "second")
	res, err := svc.Adopt(ctx, lf.ID, []library.AdoptChoice{{Folder: "Lab Show (2025)", ID: "tmdb:100"}}, domain.System)
	if err != nil || res[0].Error != "" {
		t.Fatalf("adopt: %+v %v", res, err)
	}
	id := res[0].TitleID
	e := episodes(t, s, id)["S01E02"]
	var sl mediafiles.Slot
	if err := database.Get(ctx, s.Read(), "slots", e.SlotID, &sl); err != nil || sl.FileID == nil {
		t.Fatalf("S01E02 holds no file: %+v %v", sl, err)
	}
	moved := *sl.FileID
	olderCopy(t, s, sl.ID, now.AddDate(0, 0, -90)) // an older copy filled S01E02 before this file did
	tmdb.set(remake(), "tmdb:500")
	if err := svc.Service.ChangeMatch(ctx, id, "tmdb:500", domain.System); err != nil {
		t.Fatal(err)
	}
	eps := episodes(t, s, id)
	from, to := eps["S01E02"], eps["S02E01"]
	var on int64
	if err := s.Read().QueryRow("SELECT coalesce(file_id, 0) FROM slots WHERE id = ?", to.SlotID).Scan(&on); err != nil || on != moved {
		t.Fatalf("the file is not on S02E01: %d %v", on, err)
	}
	first := firstArrivals(t, s, from.ItemID, to.ItemID)
	at := addedAt(t, s, moved)
	if got, ok := first[from.ItemID]; ok {
		t.Errorf("S01E02, now empty, first arrived %q", got)
	}
	if first[to.ItemID] != at {
		t.Errorf("S02E01 first arrived %q, want the moved file's %q", first[to.ItemID], at)
	}
}

// olderCopy puts a replaced copy that came at the given time on the Slot
// before the File it holds, as an upgrade leaves it, and returns the copy's
// stored arrival: the Slot's first arrival when the copy is the earliest.
func olderCopy(t *testing.T, s *database.Store, slotID int64, at time.Time) string {
	t.Helper()
	ctx := context.Background()
	var sl mediafiles.Slot
	if err := database.Get(ctx, s.Read(), "slots", slotID, &sl); err != nil || sl.FileID == nil {
		t.Fatalf("Slot %d holds no file: %+v %v", slotID, sl, err)
	}
	older := mediafiles.File{SlotIDs: []int64{sl.ID}, VersionID: sl.VersionID, RelativePath: fmt.Sprintf("older/%d.mkv", sl.ID), AddedAt: at,
		Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "move", Role: "main", State: "replaced"}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := database.Insert(tx, "files", &older, domain.System); err != nil {
			return err
		}
		for _, f := range []int64{older.ID, *sl.FileID} {
			if _, err := tx.Exec("UPDATE slots SET file_id = ? WHERE id = ?", f, sl.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return addedAt(t, s, older.ID)
}

// arrivedAt says a File came at the given time, and so does each Slot it
// fills, as if the File had been linked then.
func arrivedAt(t *testing.T, s *database.Store, fileID int64, at time.Time) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE files SET added_at = ? WHERE id = ?", database.FormatTime(at), fileID); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE slots SET first_file_at = (SELECT added_at FROM files WHERE id = ?) WHERE file_id = ?", fileID, fileID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func addedAt(t *testing.T, s *database.Store, fileID int64) string {
	t.Helper()
	var at string
	if err := s.Read().QueryRow("SELECT added_at FROM files WHERE id = ?", fileID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func firstArrivals(t *testing.T, s *database.Store, itemIDs ...int64) map[int64]string {
	t.Helper()
	first, err := mediafiles.FirstArrivals(context.Background(), s.Read(), itemIDs)
	if err != nil {
		t.Fatal(err)
	}
	return first
}

// labWorld is the lab show adopted with files on S01E01 and S01E02.
type labWorld struct {
	svc   *Service
	s     *database.Store
	id    int64    // the title
	dir   string   // the show folder on disk
	eps   [2]epRow // S01E01 and S01E02
	files [2]int64 // the files on them
}

func labPair(t *testing.T) labWorld {
	t.Helper()
	svc, s, _, _ := addShowService(t)
	lf := addShowFolder(t, s)
	w := labWorld{svc: svc, s: s, dir: filepath.Join(lf.Path, "Lab Show (2025)")}
	for _, n := range []string{"Lab.Show.S01E01.720p.mkv", "Lab.Show.S01E02.720p.mkv"} {
		writeFile(t, filepath.Join(w.dir, n), n)
	}
	res, err := svc.Adopt(context.Background(), lf.ID, []library.AdoptChoice{{Folder: "Lab Show (2025)", ID: "tmdb:100"}}, domain.System)
	if err != nil || res[0].Error != "" {
		t.Fatalf("adopt: %+v %v", res, err)
	}
	w.id = res[0].TitleID
	eps := episodes(t, s, w.id)
	w.eps = [2]epRow{eps["S01E01"], eps["S01E02"]}
	for i, e := range w.eps {
		w.files[i] = w.fileOn(t, e)
		if w.files[i] == 0 {
			t.Fatalf("S01E0%d holds no file", i+1)
		}
	}
	return w
}

// fileOn is the File an episode's Slot holds, 0 for none.
func (w labWorld) fileOn(t *testing.T, e epRow) int64 {
	t.Helper()
	var id int64
	if err := w.s.Read().QueryRow("SELECT coalesce(file_id, 0) FROM slots WHERE id = ?", e.SlotID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// rescan scans the show twice: marking a file missing may take its own pass.
func (w labWorld) rescan(t *testing.T) {
	t.Helper()
	for range 2 {
		if _, err := w.svc.RescanTitle(context.Background(), w.id, domain.System); err != nil {
			t.Fatal(err)
		}
	}
}

// leftover is the found note of a file in the show folder.
func (w labWorld) leftover(t *testing.T, name string) int64 {
	t.Helper()
	l, ok := leftovers(t, w.svc, w.id)[name]
	if !ok {
		t.Fatalf("%s is no leftover: %+v", name, leftovers(t, w.svc, w.id))
	}
	return l.FileID
}

// Undoing a wrong match by hand takes back the first arrival the file gave
// its episode, so the episode's real copy is new on Home's Just arrived when
// it comes. An episode an earlier copy of its own dated keeps that date.
func TestUnmatchTakesBackFirstArrival(t *testing.T) {
	w := labPair(t)
	kept := olderCopy(t, w.s, w.eps[1].SlotID, now.AddDate(0, 0, -90))
	if n, err := w.svc.UnmatchLeftovers(context.Background(), w.id, w.files[:], domain.System); err != nil || n != 2 {
		t.Fatalf("unmatch: %d %v", n, err)
	}
	first := firstArrivals(t, w.s, w.eps[0].ItemID, w.eps[1].ItemID)
	if got, ok := first[w.eps[0].ItemID]; ok {
		t.Errorf("S01E01 first arrived %q, from the file taken off it", got)
	}
	if first[w.eps[1].ItemID] != kept {
		t.Errorf("S01E02 first arrived %q, want its earlier copy's %q", first[w.eps[1].ItemID], kept)
	}
}

// Files the old app numbers the other way round are let go and placed on the
// episodes it names: each episode is dated by the file it now holds, not the
// one that left it, and an episode an earlier copy of its own dated keeps
// that date.
func TestOldNumbersTakeBackFirstArrival(t *testing.T) {
	w := labPair(t)
	arrivedAt(t, w.s, w.files[0], now.AddDate(0, 0, -60))
	arrivedAt(t, w.s, w.files[1], now.AddDate(0, 0, -30))
	kept := olderCopy(t, w.s, w.eps[1].SlotID, now.AddDate(0, 0, -90))
	old := map[string][]library.OldEpisode{
		"Lab.Show.S01E01.720p.mkv": {{Season: 1, Number: 2, AirDate: "2025-01-12", Title: "Second"}},
		"Lab.Show.S01E02.720p.mkv": {{Season: 1, Number: 1, AirDate: "2025-01-05", Title: "Pilot"}},
	}
	var lf int64
	if err := w.s.Read().QueryRow("SELECT library_folder_id FROM versions WHERE title_id = ?", w.id).Scan(&lf); err != nil {
		t.Fatal(err)
	}
	placed, _, err := w.svc.PlaceByOldEpisodes(context.Background(), w.id, lf, "Lab Show (2025)", old, true, domain.System)
	if err != nil || placed != 2 {
		t.Fatalf("placed %d: %v", placed, err)
	}
	if on := [2]int64{w.fileOn(t, w.eps[0]), w.fileOn(t, w.eps[1])}; on != [2]int64{w.files[1], w.files[0]} {
		t.Fatalf("files on S01E01 and S01E02: %v, want %v swapped", on, w.files)
	}
	first := firstArrivals(t, w.s, w.eps[0].ItemID, w.eps[1].ItemID)
	if want := addedAt(t, w.s, w.files[1]); first[w.eps[0].ItemID] != want {
		t.Errorf("S01E01 first arrived %q, want its file's %q (the file that left it came %q)", first[w.eps[0].ItemID], want, addedAt(t, w.s, w.files[0]))
	}
	if first[w.eps[1].ItemID] != kept {
		t.Errorf("S01E02 first arrived %q, want its earlier copy's %q", first[w.eps[1].ItemID], kept)
	}
}

// A better copy that takes an episode's place keeps the episode's first
// arrival, however the old copy leaves the Slot: a rescan that finds the new
// file where the old one went missing, a match by hand over a missing copy,
// and a match by hand that replaces a copy still on disk.
func TestEpisodeReplacementsKeepFirstArrival(t *testing.T) {
	ctx := context.Background()
	// later makes what comes next arrive two days after the adopt.
	later := func(w labWorld) { w.svc.Now = func() time.Time { return now.Add(48 * time.Hour) } }
	// gone deletes S01E01's file on disk; the rescans mark it missing and
	// leave it on the Slot.
	gone := func(t *testing.T, w labWorld) {
		t.Helper()
		if err := os.Remove(filepath.Join(w.dir, "Lab.Show.S01E01.720p.mkv")); err != nil {
			t.Fatal(err)
		}
	}
	// kept fails unless S01E01 holds a File other than its first, and still
	// first arrived with the first one.
	kept := func(t *testing.T, w labWorld) {
		t.Helper()
		cur := w.fileOn(t, w.eps[0])
		if cur == 0 || cur == w.files[0] {
			t.Fatalf("the new copy is not on S01E01: %d", cur)
		}
		was, is := addedAt(t, w.s, w.files[0]), addedAt(t, w.s, cur)
		if was >= is {
			t.Fatalf("the first copy came %s, not before the new one (%s)", was, is)
		}
		if got := firstArrivals(t, w.s, w.eps[0].ItemID)[w.eps[0].ItemID]; got != was {
			t.Errorf("S01E01 first arrived %q, want the first copy's %q (new copy %q)", got, was, is)
		}
	}

	t.Run("rescan finds the new copy", func(t *testing.T) {
		w := labPair(t)
		later(w)
		gone(t, w)
		writeFile(t, filepath.Join(w.dir, "Lab.Show.S01E01.1080p.mkv"), "the new copy")
		w.rescan(t)
		kept(t, w)
	})

	t.Run("match by hand over a missing copy", func(t *testing.T) {
		w := labPair(t)
		later(w)
		gone(t, w)
		writeFile(t, filepath.Join(w.dir, "take-two.mkv"), "the new copy")
		w.rescan(t)
		var state string
		if err := w.s.Read().QueryRow("SELECT state FROM files WHERE id = ?", w.files[0]).Scan(&state); err != nil || state != "missing" || w.fileOn(t, w.eps[0]) != w.files[0] {
			t.Fatalf("the old copy is not missing on its Slot: %s %v", state, err)
		}
		m := library.LeftoverMatch{FileID: w.leftover(t, "take-two.mkv"), EpisodeIDs: []int64{w.eps[0].ItemID}}
		if out, err := w.svc.MatchLeftovers(ctx, w.id, []library.LeftoverMatch{m}, false, domain.System); err != nil || !out[0].Linked {
			t.Fatalf("match %+v %v", out, err)
		}
		kept(t, w)
	})

	t.Run("match by hand that replaces", func(t *testing.T) {
		w := labPair(t)
		later(w)
		writeFile(t, filepath.Join(w.dir, "take-two.mkv"), "the new copy")
		w.rescan(t)
		m := library.LeftoverMatch{FileID: w.leftover(t, "take-two.mkv"), EpisodeIDs: []int64{w.eps[0].ItemID}}
		if out, err := w.svc.MatchLeftovers(ctx, w.id, []library.LeftoverMatch{m}, true, domain.System); err != nil || !out[0].Linked {
			t.Fatalf("replace %+v %v", out, err)
		}
		kept(t, w)
	})
}
