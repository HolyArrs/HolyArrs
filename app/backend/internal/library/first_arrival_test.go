package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// firstArrival is when Home's Just arrived says the movie first arrived, ""
// when it has no date.
func firstArrival(t *testing.T, s *database.Store, titleID int64) string {
	t.Helper()
	var item int64
	if err := s.Read().QueryRow("SELECT id FROM items WHERE title_id = ?", titleID).Scan(&item); err != nil {
		t.Fatal(err)
	}
	first, err := mediafiles.FirstArrivals(context.Background(), s.Read(), []int64{item})
	if err != nil {
		t.Fatal(err)
	}
	return first[item]
}

// addedAt is the stored arrival of a File.
func addedAt(t *testing.T, s *database.Store, fileID int64) string {
	t.Helper()
	var at string
	if err := s.Read().QueryRow("SELECT added_at FROM files WHERE id = ?", fileID).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// keptFirstArrival fails unless the movie's Slot holds a File other than
// first, which came in later, and the movie still first arrived with first.
func keptFirstArrival(t *testing.T, s *database.Store, titleID, first int64) {
	t.Helper()
	sl := slotsOf(t, s, titleID)[0]
	if sl.FileID == nil || *sl.FileID == first {
		t.Fatalf("the new copy is not on the Slot: %+v", sl)
	}
	was, cur := addedAt(t, s, first), addedAt(t, s, *sl.FileID)
	if was >= cur {
		t.Fatalf("the first copy came %s, not before the new one (%s)", was, cur)
	}
	if got := firstArrival(t, s, titleID); got != was {
		t.Errorf("first arrival %q, want the first copy's %q (new copy %q)", got, was, cur)
	}
}

// A better copy that takes the place of a movie's file keeps the movie's first
// arrival, so Just arrived does not call it new, also when the old file is
// taken off its Slot first, which empties the slot_ids that were the only
// link back to it.
func TestUnlinkedFileKeepsFirstArrival(t *testing.T) {
	ctx := context.Background()
	at := func(svc *Service, d time.Duration) { svc.Now = func() time.Time { return now.Add(d) } }

	// The file swapped on disk, which the next rescan finds.
	t.Run("swap on disk", func(t *testing.T) {
		svc, s, id, rel := movieWithFoundCopy(t, "")
		_, lf := folderOfMovie(t, s, id)
		if _, err := svc.Rescan(ctx, domain.System); err != nil {
			t.Fatal(err)
		}
		old := slotsOf(t, s, id)[0]
		if old.FileID == nil {
			t.Fatal("the first copy was not linked")
		}
		at(svc, 48*time.Hour)
		if err := os.Remove(filepath.Join(lf.Path, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(lf.Path, filepath.Dir(filepath.FromSlash(rel)), "Dune.Part.Two.2024.2160p.WEB-DL.H265-GRP.mkv"), "the new copy")
		if _, err := svc.Rescan(ctx, domain.System); err != nil {
			t.Fatal(err)
		}
		keptFirstArrival(t, s, id, *old.FileID)
	})

	// A match by hand that replaces the copy the movie has.
	t.Run("match by hand that replaces", func(t *testing.T) {
		svc, s, id, rel := movieWithFoundCopy(t, "")
		_, lf := folderOfMovie(t, s, id)
		other := filepath.ToSlash(filepath.Join(filepath.Dir(rel), "Dune.Part.Two.2024.2160p.WEB-DL.mkv"))
		writeFile(t, filepath.Join(lf.Path, filepath.FromSlash(other)), "second copy")
		if _, err := svc.Rescan(ctx, domain.System); err != nil {
			t.Fatal(err)
		}
		ls, err := svc.Leftovers(ctx, id)
		if err != nil || len(ls) != 2 {
			t.Fatalf("leftovers %+v %v", ls, err)
		}
		by := map[string]int64{}
		for _, l := range ls {
			by[l.RelativePath] = l.FileID
		}
		at(svc, time.Hour)
		if out, err := svc.MatchLeftovers(ctx, id, []LeftoverMatch{{FileID: by[rel]}}, false, domain.System); err != nil || !out[0].Linked {
			t.Fatalf("match %+v %v", out, err)
		}
		at(svc, 48*time.Hour)
		if out, err := svc.MatchLeftovers(ctx, id, []LeftoverMatch{{FileID: by[other]}}, true, domain.System); err != nil || !out[0].Linked {
			t.Fatalf("replace %+v %v", out, err)
		}
		keptFirstArrival(t, s, id, by[rel])
	})

	// The file deleted on disk of a movie kept up to date, so it is wanted
	// again. The new copy is found by a rescan here; how it comes in does not
	// matter, the delete is what took the old file off its Slot.
	t.Run("wanted again after a delete", func(t *testing.T) {
		svc, lib, heat := lookAgainLibrary(t)
		s := svc.Store
		old := slotsOf(t, s, heat)[0]
		if old.FileID == nil {
			t.Fatal("Heat has no file")
		}
		at(svc, time.Hour)
		folder := filepath.Join(lib, "Heat (1995) {tmdb-949}")
		if err := os.Remove(filepath.Join(folder, "heat.avi")); err != nil {
			t.Fatal(err)
		}
		if r, err := svc.Rescan(ctx, domain.System); err != nil || r.Missing != 1 {
			t.Fatalf("%+v %v", r, err)
		}
		if state, hasFile := heatSlot(t, svc, heat); state != "wanted" || hasFile {
			t.Fatalf("Heat is %s, file kept %v", state, hasFile)
		}
		at(svc, 48*time.Hour)
		writeFile(t, filepath.Join(folder, "Heat.1995.1080p.BluRay.x264-GRP.mkv"), "the new copy")
		if _, err := svc.Rescan(ctx, domain.System); err != nil {
			t.Fatal(err)
		}
		keptFirstArrival(t, s, heat, *old.FileID)
	})
}

// A changed match keeps the first arrival of a Slot whose file stays: its
// earlier copies were files of that same Slot, fetched under the old match
// just as the file it has now was, so a recent upgrade does not show as new.
func TestChangeMatchKeepsFirstArrivalOfAStayingFile(t *testing.T) {
	svc, s, id := wrongMovie(t)
	ctx := context.Background()
	sl := slotsOf(t, s, id)[0]
	if sl.FileID == nil {
		t.Fatal("no file linked")
	}
	cur := *sl.FileID
	// The movie first came a year ago; the file it has now is a recent upgrade.
	older := mediafiles.File{SlotIDs: []int64{sl.ID}, VersionID: sl.VersionID, RelativePath: "Paper Harbor (1972)/older.mkv", AddedAt: time.Now().AddDate(-1, 0, 0),
		Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "move", Role: "main", State: "replaced"}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := database.Insert(tx, "files", &older, domain.System); err != nil {
			return err
		}
		for _, f := range []int64{older.ID, cur} {
			if _, err := tx.Exec("UPDATE slots SET file_id = ? WHERE id = ?", f, sl.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := addedAt(t, s, older.ID)
	if got := firstArrival(t, s, id); got != want {
		t.Fatalf("before: first arrival %q, want the older copy's %q", got, want)
	}
	if err := svc.ChangeMatch(ctx, id, "tmdb:2025", domain.System); err != nil {
		t.Fatal(err)
	}
	if after := slotsOf(t, s, id)[0]; after.FileID == nil || *after.FileID != cur {
		t.Fatalf("the file did not stay on the Slot: %+v", after)
	}
	if got := firstArrival(t, s, id); got != want {
		t.Errorf("after: first arrival %q, want the older copy's %q (the current file came %q)", got, want, addedAt(t, s, cur))
	}
}

// A movie's copy was deleted in HolyArrs, so its Slot is empty but keeps the
// date. Once the match is changed, no File of the old match is left to vouch
// for it, so the copy that comes for the new match is dated by its own
// arrival.
func TestChangeMatchClearsFirstArrivalOfAnEmptySlot(t *testing.T) {
	svc, s, id := wrongMovie(t)
	ctx := context.Background()
	sl := slotsOf(t, s, id)[0]
	if sl.FileID == nil {
		t.Fatal("no file linked")
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE files SET state = 'gone' WHERE id = ?", *sl.FileID); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE slots SET file_id = NULL WHERE id = ?", sl.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := firstArrival(t, s, id); got == "" {
		t.Fatal("before: the empty Slot lost its first arrival")
	}
	if err := svc.ChangeMatch(ctx, id, "tmdb:2025", domain.System); err != nil {
		t.Fatal(err)
	}
	if got := firstArrival(t, s, id); got != "" {
		t.Errorf("after: first arrival %q, want none", got)
	}
}

// A person links an album folder by hand, and each track file leaves the
// track a scan wrongly put it on for its own: the track it left loses the
// first arrival the file gave it, so it is dated by the file it gets. A track
// an earlier copy of its own dated keeps that date.
func TestLinkByHandTakesBackFirstArrival(t *testing.T) {
	svc, s, lf, partID, slots := albumFolderWorld(t)
	ctx := context.Background()
	names := []string{"01 - AF607105.mp3", "02 - 5_55.mp3", "03 - The Operation.mp3"}
	for _, n := range names {
		id3File(t, filepath.Join(lf.Path, "Charlotte Gainsbourg", "Unsorted 2006", n), 100)
	}
	if _, err := svc.Rescan(ctx, domain.System); err != nil {
		t.Fatal(err)
	}
	var files [3]int64
	for i, n := range names {
		if err := s.Read().QueryRow("SELECT id FROM files WHERE relative_path = ?", "Charlotte Gainsbourg/Unsorted 2006/"+n).Scan(&files[i]); err != nil {
			t.Fatalf("%s has no row: %v", n, err)
		}
	}
	// Track 2 had a copy of its own first. Then the first file was put on
	// track 2 and the second on track 3.
	var version int64
	if err := s.Read().QueryRow("SELECT version_id FROM slots WHERE id = ?", slots[1]).Scan(&version); err != nil {
		t.Fatal(err)
	}
	older := mediafiles.File{SlotIDs: []int64{slots[1]}, VersionID: version, RelativePath: "Charlotte Gainsbourg/Older/02.mp3", AddedAt: now.AddDate(0, 0, -90),
		Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "move", Role: "main", State: "replaced"}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "files", &older, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	runSQL(t, s, "UPDATE slots SET file_id = ?, state = 'in_library' WHERE id = ?", older.ID, slots[1])
	wrong := func(file, slot int64, at time.Time) {
		runSQL(t, s, "UPDATE files SET added_at = ?, origin = 'adopted', leftover_reason = NULL, slot_ids = json_array(?) WHERE id = ?", database.FormatTime(at), slot, file)
		runSQL(t, s, "UPDATE slots SET file_id = ?, state = 'in_library' WHERE id = ?", file, slot)
	}
	wrong(files[0], slots[1], now.AddDate(0, 0, -60))
	wrong(files[1], slots[2], now.AddDate(0, 0, -30))

	out, err := svc.LinkAlbumFolder(ctx, partID, "Unsorted 2006", domain.System)
	if err != nil || out.Linked != 3 {
		t.Fatalf("link by hand: %+v %v", out, err)
	}
	linked := linkedPaths(t, s)
	want := []string{addedAt(t, s, files[0]), addedAt(t, s, older.ID), addedAt(t, s, files[2])}
	for i, sl := range slots {
		if filepath.Base(linked[sl]) != names[i] {
			t.Fatalf("track %d holds %q", i+1, linked[sl])
		}
		var item int64
		if err := s.Read().QueryRow("SELECT item_id FROM slots WHERE id = ?", sl).Scan(&item); err != nil {
			t.Fatal(err)
		}
		first, err := mediafiles.FirstArrivals(ctx, s.Read(), []int64{item})
		if err != nil {
			t.Fatal(err)
		}
		if first[item] != want[i] {
			t.Errorf("track %d first arrived %q, want %q", i+1, first[item], want[i])
		}
	}
}
