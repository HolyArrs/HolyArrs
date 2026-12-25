package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// seasonWorld is a show with three episodes of season 1 in the Library, all
// kept up to date, and the season's own row.
func seasonWorld(t *testing.T) (*showWorld, testShow) {
	t.Helper()
	w := newShowWorld(t)
	sh := w.addShow(t, "Old Show", 1990, "Old Show", 3)
	one := 1
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		p := mediafiles.Part{TitleID: sh.id, Kind: "season", Number: &one, Name: "Season 1", KeepUpToDate: true, SourceIDs: map[string]string{}, Pressings: []mediafiles.Pressing{}}
		id, err := database.Insert(tx, "parts", &p, domain.System)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE items SET keep_up_to_date = 1, part_id = ? WHERE title_id = ?", id, sh.id); err != nil {
			return err
		}
		for _, f := range sh.files {
			if _, err := tx.Exec("UPDATE slots SET file_id = ? WHERE id = ?", f.ID, f.SlotIDs[0]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return w, sh
}

func (w *showWorld) episodeState(t *testing.T, f mediafiles.File) (keep, filled bool, state string) {
	t.Helper()
	if err := w.s.Read().QueryRow("SELECT i.keep_up_to_date, s.file_id IS NOT NULL, s.state FROM slots s JOIN items i ON i.id = s.item_id WHERE s.id = ?",
		f.SlotIDs[0]).Scan(&keep, &filled, &state); err != nil {
		t.Fatal(err)
	}
	return keep, filled, state
}

func (w *showWorld) seasonKept(t *testing.T, titleID int64) (keep bool) {
	t.Helper()
	if err := w.s.Read().QueryRow("SELECT keep_up_to_date FROM parts WHERE title_id = ? AND kind = 'season'", titleID).Scan(&keep); err != nil {
		t.Fatal(err)
	}
	return keep
}

func (w *showWorld) checkEnded(t *testing.T, f mediafiles.File) {
	t.Helper()
	if keep, filled, state := w.episodeState(t, f); keep || filled || state != string(mediafiles.SlotWanted) || w.exists(f.RelativePath) {
		t.Fatalf("%s was deleted: keep %v, filled %v, state %s", f.RelativePath, keep, filled, state)
	}
}

func (w *showWorld) checkUntouched(t *testing.T, f mediafiles.File) {
	t.Helper()
	if keep, filled, state := w.episodeState(t, f); !keep || !filled || state != string(mediafiles.SlotInLibrary) || !w.exists(f.RelativePath) || w.pathOf(t, f.ID) != f.RelativePath {
		t.Fatalf("%s should have stayed: keep %v, filled %v, state %s, path %s", f.RelativePath, keep, filled, state, w.pathOf(t, f.ID))
	}
}

// A season delete the disk stops part way: the episodes whose files went are
// out of the Library and not fetched again, the others and the season keep
// everything, and the same delete tried again ends the season.
func TestDeleteSeasonFailsPartWayThenRetries(t *testing.T) {
	for _, atOnce := range []bool{false, true} {
		w, sh := seasonWorld(t)
		ctx := context.Background()
		rules := importer.DefaultFileRules()
		rules.DeleteAtOnce = atOnce
		if err := importer.SaveFileRules(ctx, w.s, rules, domain.System); err != nil {
			t.Fatal(err)
		}
		broken := true
		pd, pl := deleteHeld, linkFile
		t.Cleanup(func() { deleteHeld, linkFile = pd, pl })
		deleteHeld = func(root, rel string) error {
			if broken && strings.Contains(rel, "S01E02") {
				return errors.New("disk said no")
			}
			return pd(root, rel)
		}
		linkFile = func(from, to string) error {
			if broken && strings.Contains(from, "S01E02") {
				return os.ErrExist // any other error falls back to a rename
			}
			return pl(from, to)
		}
		one := 1
		sc, c := RemoveScope{Season: &one}, RemoveChoice{DeleteFiles: true}
		p, err := w.svc.RemoveEpisodes(ctx, sh.id, sc, c, true, domain.System)
		if err == nil || p.Applied || len(p.Held) != 1 {
			t.Fatalf("at once %v: %+v %v", atOnce, p, err)
		}
		w.checkEnded(t, sh.files[0])
		w.checkUntouched(t, sh.files[1])
		w.checkUntouched(t, sh.files[2])
		if !w.seasonKept(t, sh.id) {
			t.Fatal("the season was ended although two of its episodes stay")
		}

		broken = false
		p, err = w.svc.RemoveEpisodes(ctx, sh.id, sc, c, true, domain.System)
		if err != nil || !p.Applied || len(p.Held) != 2 {
			t.Fatalf("at once %v, retry: %+v %v", atOnce, p, err)
		}
		for _, f := range sh.files {
			w.checkEnded(t, f)
		}
		if w.seasonKept(t, sh.id) {
			t.Fatal("the season is still kept up to date")
		}
		if held, err := w.svc.HeldFiles(ctx, 0); err != nil || !atOnce && len(held) != 3 {
			t.Fatalf("restorable copies %+v %v", held, err)
		}
	}
}

// Closing the page while a season is deleted stops at the next file; what
// went before that is recorded all the same. After the last file there is
// nothing left to stop, so the delete finishes.
func TestDeleteSeasonCancelledPartWay(t *testing.T) {
	for at := 1; at <= 3; at++ {
		w, sh := seasonWorld(t)
		rules := importer.DefaultFileRules()
		rules.DeleteAtOnce = true
		if err := importer.SaveFileRules(context.Background(), w.s, rules, domain.System); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		pd := deleteHeld
		t.Cleanup(func() { deleteHeld = pd })
		deleteHeld = func(root, rel string) error {
			if calls++; calls == at {
				defer cancel()
			}
			return pd(root, rel)
		}
		one := 1
		p, err := w.svc.RemoveEpisodes(ctx, sh.id, RemoveScope{Season: &one}, RemoveChoice{DeleteFiles: true}, true, domain.System)
		cancel()
		deleteHeld = pd
		if len(p.Held) != at || (err == nil) != (at == 3) || p.Applied != (at == 3) {
			t.Fatalf("cancelled at %d: %+v %v", at, p, err)
		}
		for i, f := range sh.files {
			if i < at {
				w.checkEnded(t, f)
			} else {
				w.checkUntouched(t, f)
			}
		}
		if w.seasonKept(t, sh.id) != (at != 3) {
			t.Fatalf("cancelled at %d: season kept %v", at, w.seasonKept(t, sh.id))
		}
	}
}

// An album whose delete stops part way stays in the Library with its other
// tracks, so it can be deleted again.
func TestDeleteAlbumFailsPartWay(t *testing.T) {
	svc, _, id := adoptedLabBand(t)
	ctx := context.Background()
	album := partOf(t, svc, id, rgOld)
	calls := 0
	pl := linkFile
	t.Cleanup(func() { linkFile = pl })
	linkFile = func(from, to string) error {
		if calls++; calls == 2 {
			return os.ErrExist
		}
		return pl(from, to)
	}
	sc, c := RemoveScope{AlbumID: &album}, RemoveChoice{DeleteFiles: true}
	if p, err := svc.RemoveEpisodes(ctx, id, sc, c, true, domain.System); err == nil || len(p.Held) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	count := func() (in, out int) {
		for _, tr := range tracksOf(t, svc.Store, album) {
			switch {
			case tr.State == mediafiles.SlotInLibrary || tr.State == mediafiles.SlotBetterWanted:
				in++
			case tr.State == mediafiles.SlotWanted && !tr.Keep:
				out++
			}
		}
		return in, out
	}
	if in, out := count(); in != 3 || out != 1 {
		t.Fatalf("%d tracks in the Library and %d deleted, want 3 and 1", in, out)
	}
	var included bool
	if err := svc.Store.Read().QueryRow("SELECT included FROM parts WHERE id = ?", album).Scan(&included); err != nil || !included {
		t.Fatalf("the album left the Library with tracks still in it: %v", err)
	}
	if p, err := svc.RemoveEpisodes(ctx, id, sc, c, true, domain.System); err != nil || len(p.Held) != 3 {
		t.Fatalf("retry %+v %v", p, err)
	}
	if in, out := count(); in != 0 || out != 4 {
		t.Fatalf("after the retry %d in the Library, %d deleted", in, out)
	}
}

// An episode file already deleted outside HolyArrs does not stop the season's
// other files. A Library folder that is empty, as when its share is not
// mounted, still stops the delete and changes nothing.
func TestDeleteSeasonWithAFileAlreadyGone(t *testing.T) {
	w, sh := seasonWorld(t)
	ctx := context.Background()
	one := 1
	sc, c := RemoveScope{Season: &one}, RemoveChoice{DeleteFiles: true}
	if err := os.Remove(filepath.Join(w.lf.Path, filepath.FromSlash(sh.files[1].RelativePath))); err != nil {
		t.Fatal(err)
	}
	p, err := w.svc.RemoveEpisodes(ctx, sh.id, sc, c, true, domain.System)
	if err != nil || len(p.Held) != 2 || len(p.Kept) != 1 || p.Kept[0].Why != "kept: the file is not on disk" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, f := range sh.files {
		w.checkEnded(t, f)
	}
	// The gone file is not held, so there is nothing to restore; a second
	// delete finds nothing left.
	if f := fileRow(t, w.s, sh.files[1].ID); f.State != "missing" || f.Origin != "found" || f.RelativePath != sh.files[1].RelativePath {
		t.Fatalf("the gone file's row %+v", f)
	}
	if held, err := w.svc.HeldFiles(ctx, 0); err != nil || len(held) != 2 {
		t.Fatalf("restorable copies %+v %v", held, err)
	}
	if p, err := w.svc.RemoveEpisodes(ctx, sh.id, sc, c, true, domain.System); err != nil || len(p.Held)+len(p.Kept) != 0 {
		t.Fatalf("again: %+v %v", p, err)
	}

	w, sh = seasonWorld(t)
	if err := os.RemoveAll(filepath.Join(w.lf.Path, "Old Show")); err != nil {
		t.Fatal(err)
	}
	if p, err := w.svc.RemoveEpisodes(ctx, sh.id, sc, c, true, domain.System); err == nil || p.Applied || len(p.Held) != 0 {
		t.Fatalf("an empty folder was taken for deleted files: %+v %v", p, err)
	}
	for _, f := range sh.files {
		if keep, filled, _ := w.episodeState(t, f); !keep || !filled {
			t.Fatalf("%s changed", f.RelativePath)
		}
	}
	if !w.seasonKept(t, sh.id) {
		t.Fatal("the season was ended")
	}
}

// wantedAgain says a search would fetch the Slot now: its own choice wins
// over its episode's.
func (w *showWorld) wantedAgain(t *testing.T, slotID int64) (yes bool) {
	t.Helper()
	if err := w.s.Read().QueryRow("SELECT s.state = 'wanted' AND "+mediafiles.SlotKeptSQL("i.keep_up_to_date = 1")+
		" FROM slots s JOIN items i ON i.id = s.item_id JOIN versions v ON v.id = s.version_id WHERE s.id = ?", slotID).Scan(&yes); err != nil {
		t.Fatal(err)
	}
	return yes
}

// An episode kept on its own in one Version is not fetched again once its
// file is deleted, by a whole delete or one that stops part way. The same
// choice on Slots whose files stay is left alone.
func TestDeleteSeasonEndsTheSlotsOwnKeep(t *testing.T) {
	for _, partWay := range []bool{true, false} {
		w, sh := seasonWorld(t)
		ctx := context.Background()
		v, err := AddVersion(ctx, w.s, sh.id, VersionInput{Label: "4K"}, nil, now, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		// Another Version's copy of the first episode, only found on disk: kept.
		var other int64
		if err := w.s.Read().QueryRow("SELECT s.id FROM slots s WHERE s.version_id = ? AND s.item_id = (SELECT item_id FROM slots WHERE id = ?)",
			v.ID, sh.files[0].SlotIDs[0]).Scan(&other); err != nil {
			t.Fatal(err)
		}
		f := mediafiles.File{SlotIDs: []int64{other}, VersionID: v.ID, RelativePath: "Old Show 4K/S01E01.mkv", Size: 5, AddedAt: now, Languages: []string{},
			MediaInfo: map[string]any{}, Origin: "found", PlacedBy: "none", Role: "main", State: "present"}
		writeFile(t, filepath.Join(w.lf.Path, filepath.FromSlash(f.RelativePath)), "video")
		if err := w.s.Write(ctx, func(tx *sql.Tx) error {
			id, err := database.Insert(tx, "files", &f, domain.System)
			if err != nil {
				return err
			}
			_, err = tx.Exec("UPDATE slots SET file_id = ?, state = 'in_library' WHERE id = ?", id, other)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		runSQL(t, w.s, "UPDATE slots SET keep_up_to_date = 1 WHERE file_id IS NOT NULL")
		pl := linkFile
		t.Cleanup(func() { linkFile = pl })
		linkFile = func(from, to string) error {
			if partWay && strings.Contains(from, "S01E02") {
				return os.ErrExist
			}
			return pl(from, to)
		}
		one := 1
		p, err := w.svc.RemoveEpisodes(ctx, sh.id, RemoveScope{Season: &one}, RemoveChoice{DeleteFiles: true}, true, domain.System)
		linkFile = pl
		if (err != nil) != partWay {
			t.Fatalf("part way %v: %+v %v", partWay, p, err)
		}
		gone := map[int64]bool{}
		for _, h := range p.Held {
			gone[h.FileID] = true
		}
		if want := map[bool]int{false: 3, true: 1}[partWay]; len(gone) != want {
			t.Fatalf("part way %v: %d files went, want %d", partWay, len(gone), want)
		}
		for _, f := range sh.files {
			if gone[f.ID] {
				w.checkEnded(t, f)
				if w.wantedAgain(t, f.SlotIDs[0]) {
					t.Fatalf("part way %v: %s is fetched again", partWay, f.RelativePath)
				}
			}
		}
		for _, sl := range slotsOf(t, w.s, sh.id) {
			if sl.FileID != nil && (sl.KeepUpToDate == nil || !*sl.KeepUpToDate) {
				t.Fatalf("part way %v: a Slot whose file stayed lost its choice: %+v", partWay, sl)
			}
		}
		if !w.exists(f.RelativePath) {
			t.Fatal("the other Version's file went")
		}
	}
}

// A track file already gone from disk leaves the Library with its album.
func TestDeleteAlbumWithATrackAlreadyGone(t *testing.T) {
	svc, lf, id := adoptedLabBand(t)
	ctx := context.Background()
	album := partOf(t, svc, id, rgOld)
	sc, c := RemoveScope{AlbumID: &album}, RemoveChoice{DeleteFiles: true}
	dry, err := svc.RemoveEpisodes(ctx, id, sc, c, false, domain.System)
	if err != nil || len(dry.Held) != 4 {
		t.Fatalf("%+v %v", dry, err)
	}
	if err := os.Remove(filepath.Join(lf.Path, filepath.FromSlash(dry.Held[1].Path))); err != nil {
		t.Fatal(err)
	}
	if p, err := svc.RemoveEpisodes(ctx, id, sc, c, true, domain.System); err != nil || !p.Applied || len(p.Held) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, tr := range tracksOf(t, svc.Store, album) {
		if tr.Keep || tr.State != mediafiles.SlotWanted {
			t.Fatalf("track %+v", tr)
		}
	}
}
