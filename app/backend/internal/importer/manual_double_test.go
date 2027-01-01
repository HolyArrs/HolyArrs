package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A double imported by hand, or from a watched folder, fills both episodes too.
func TestByHandDoubleFillsBoth(t *testing.T) {
	const double = "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv"
	const rel = "Copper Valley (2025)/Season 1/Copper Valley - S01E01-E02 - The Mill + Flood 1080p WEB.mkv"
	for what, pick := range map[string]int{"watched folder": 0, "picked for the first": 1, "picked for the second": 2} {
		t.Run(what, func(t *testing.T) {
			w := showSetup(t, nil)
			ctx := context.Background()
			drop := t.TempDir()
			p := filepath.Join(drop, double)
			write(t, p, 2048)
			old := time.Now().Add(-time.Hour)
			_ = os.Chtimes(p, old, old)
			told := slotMessages{}
			im := &Importer{Store: w.s, Live: told}
			if _, err := SaveWatchFolders(ctx, w.s, []string{drop}, domain.System); err != nil {
				t.Fatal(err)
			}
			if pick == 0 {
				if err := im.WatchPass(ctx); err != nil {
					t.Fatal(err)
				}
			} else if res, err := im.ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[pick], Mode: "move"}}, domain.System); err != nil || res[0].Outcome != "placed" {
				t.Fatalf("%v %+v", err, res)
			}
			a, b := w.slot(t, 1), w.slot(t, 2)
			if a.FileID == nil || b.FileID == nil || *a.FileID != *b.FileID || a.State != b.State || told[w.slots[1]] != a.State || told[w.slots[2]] != b.State {
				t.Fatalf("S01E01 %+v, S01E02 %+v, told %v", a, b, told)
			}
			want := []int64{w.slots[1], w.slots[2]}
			f := w.file(t, *a.FileID)
			slices.Sort(f.SlotIDs) // the picked episode is listed first
			if f.RelativePath != rel || !slices.Equal(f.SlotIDs, want) {
				t.Errorf("%s fills %v, want %s for %v", f.RelativePath, f.SlotIDs, rel, want)
			}
			es, _, err := w.s.Events(ctx, database.EventFilter{Kinds: []string{"import_done"}})
			if err != nil || len(es) != 1 {
				t.Fatalf("import events %+v %v", es, err)
			}
			if got, _ := es[0].Data["slot_ids"].([]any); len(got) != 2 {
				t.Errorf("History tells of %v, want both", es[0].Data["slot_ids"])
			}
		})
	}
}

// The second episode takes the file only by the automatic import's rules, and
// a pick the name does not say fills that episode alone.
func TestByHandDoubleLeavesTheOtherEpisode(t *testing.T) {
	const oldRel = "Copper Valley (2025)/Season 1/Copper.Valley.S01E02.720p.HDTV.H264-OLD.mkv"
	cases := map[string]struct {
		file  string
		pick  int
		state mediafiles.SlotState // S01E02's
		copy  bool                 // S01E02 has a file
		label string
	}{
		"has a copy":          {pick: 1, state: mediafiles.SlotInLibrary, copy: true, label: "S01E01-E02"},
		"downloading":         {pick: 1, state: mediafiles.SlotDownloading, label: "S01E01-E02"},
		"searching":           {pick: 1, state: mediafiles.SlotSearching, label: "S01E01-E02"},
		"removed":             {pick: 1, state: mediafiles.SlotRemoved, label: "S01E01-E02"},
		"another episode":     {pick: 3, state: mediafiles.SlotWanted, label: "S01E03"},
		"not in the Library":  {file: "Copper.Valley.S01E04E05.1080p.WEB.H264-HOLYARRS.mkv", pick: 4, state: mediafiles.SlotWanted, label: "S01E04"},
		"a number in a title": {file: "Copper.Valley.S01E01-4.Days.1080p.WEB.H264-HOLYARRS.mkv", pick: 1, state: mediafiles.SlotWanted, label: "S01E01"},
	}
	for what, c := range cases {
		t.Run(what, func(t *testing.T) {
			w := showSetup(t, nil)
			ctx := context.Background()
			if c.file == "" {
				c.file = "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv"
			}
			if c.copy {
				write(t, filepath.Join(w.lib, filepath.FromSlash(oldRel)), 4096)
				w.addCopy(t, 2, oldRel)
			}
			w.setSlot(t, 2, c.state, 0)
			before := w.slot(t, 2)
			drop := t.TempDir()
			p := filepath.Join(drop, c.file)
			write(t, p, 2048)
			if _, err := SaveWatchFolders(ctx, w.s, []string{drop}, domain.System); err != nil {
				t.Fatal(err)
			}
			res, err := (&Importer{Store: w.s}).ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[c.pick]}}, domain.System)
			if err != nil || res[0].Outcome != "placed" {
				t.Fatalf("%v %+v", err, res)
			}
			f := w.file(t, res[0].FileID)
			if !slices.Equal(f.SlotIDs, []int64{w.slots[c.pick]}) || !strings.Contains(f.RelativePath, " - "+c.label+" - ") {
				t.Errorf("%s fills %v, want %s for episode %d alone", f.RelativePath, f.SlotIDs, c.label, c.pick)
			}
			if after := w.slot(t, 2); !reflect.DeepEqual(after, before) {
				t.Errorf("S01E02 changed from %+v to %+v", before, after)
			}
		})
	}
}

// Replacing the picked episode's copy fills an empty second one too; a failed
// placing changes neither; a name only the second's copy has is not taken.
func TestByHandDoubleReplaceFailAndTakenName(t *testing.T) {
	const double = "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv"
	const rel = "Copper Valley (2025)/Season 1/Copper Valley - S01E01-E02 - The Mill + Flood 1080p WEB.mkv"
	const oldRel = "Copper Valley (2025)/Season 1/Copper.Valley.S01E01.720p.HDTV.H264-OLD.mkv"
	setupDouble := func(t *testing.T) (showWorld, string) {
		w := showSetup(t, nil)
		drop := t.TempDir()
		p := filepath.Join(drop, double)
		write(t, p, 2048)
		if _, err := SaveWatchFolders(context.Background(), w.s, []string{drop}, domain.System); err != nil {
			t.Fatal(err)
		}
		return w, p
	}
	ctx := context.Background()
	t.Run("replace", func(t *testing.T) {
		w, p := setupDouble(t)
		write(t, filepath.Join(w.lib, filepath.FromSlash(oldRel)), 4096)
		w.addCopy(t, 1, oldRel)
		res, err := (&Importer{Store: w.s}).ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[1], Replace: true}}, domain.System)
		if err != nil || res[0].Outcome != "placed" {
			t.Fatalf("%v %+v", err, res)
		}
		if f := w.file(t, res[0].FileID); len(f.SlotIDs) != 2 || !slices.Contains(f.SlotIDs, w.slots[2]) {
			t.Errorf("the file fills %v, want both", f.SlotIDs)
		}
	})
	t.Run("placing fails", func(t *testing.T) {
		w, p := setupDouble(t)
		a, b := w.slot(t, 1), w.slot(t, 2)
		im := &Importer{Store: w.s, Ops: Ops{Link: func(string, string) error { return os.ErrPermission }, Copy: func(string, string) error { return os.ErrPermission }}}
		res, err := im.ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[1]}}, domain.System)
		if err != nil || res[0].Outcome == "placed" {
			t.Fatalf("%v %+v", err, res)
		}
		if !reflect.DeepEqual(w.slot(t, 1), a) || !reflect.DeepEqual(w.slot(t, 2), b) {
			t.Errorf("an episode changed: %+v %+v", w.slot(t, 1), w.slot(t, 2))
		}
	})
	t.Run("the name is the other's copy", func(t *testing.T) {
		w, p := setupDouble(t)
		write(t, filepath.Join(w.lib, filepath.FromSlash(rel)), 2048)
		w.addCopy(t, 2, rel)
		res, err := (&Importer{Store: w.s}).ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[1]}}, domain.System)
		if err != nil || res[0].Outcome != "refused" || !strings.Contains(res[0].Error, "as the copy of S01E02") {
			t.Fatalf("%v %+v", err, res)
		}
		if w.slot(t, 1).FileID != nil {
			t.Error("S01E01 got a file")
		}
	})
}

// A hidden file name in a download of a double is read from the grab.
func TestByHandDoubleNamedByTheGrab(t *testing.T) {
	w := showSetup(t, []int{1}, "abc123.mkv")
	ctx := context.Background()
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE releases SET name = 'Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS'"); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE slots SET state = 'needs_a_decision' WHERE id = ?", w.slots[1])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(w.dl, packName, "abc123.mkv")
	res, err := (&Importer{Store: w.s, SavePath: w.dl}).ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[1]}}, domain.System)
	if err != nil || res[0].Outcome != "placed" {
		t.Fatalf("%v %+v", err, res)
	}
	if f := w.file(t, res[0].FileID); len(f.SlotIDs) != 2 || !slices.Contains(f.SlotIDs, w.slots[2]) {
		t.Errorf("%s fills %v, want both", f.RelativePath, f.SlotIDs)
	}
}

// addCopy gives episode n a copy at this Library path.
func (w showWorld) addCopy(t *testing.T, n int, rel string) {
	t.Helper()
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		id, err := database.Insert(tx, "files", &mediafiles.File{SlotIDs: []int64{w.slots[n]}, VersionID: w.vID, RelativePath: rel, Size: 4096,
			Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}, domain.System)
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?", id, w.slots[n])
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// An episode picked for its own file stays for that file, whichever goes
// first, by hand and from a watched folder.
func TestByHandDoubleLeavesAPickedEpisode(t *testing.T) {
	const e12 = "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv"
	const e2 = "Copper.Valley.S01E02.1080p.WEB.H264-HOLYARRS.mkv"
	const e23 = "Copper.Valley.S01E02E03.1080p.WEB.H264-HOLYARRS.mkv"
	for what, c := range map[string]struct {
		files []string
		picks []int
		want  map[string][]int // the episodes each file fills
	}{
		"double first": {[]string{e12, e2}, []int{1, 2}, map[string][]int{"S01E01-E02": {1}, "S01E02": {2}}},
		"double last":  {[]string{e2, e12}, []int{2, 1}, map[string][]int{"S01E01-E02": {1}, "S01E02": {2}}},
		"two doubles":  {[]string{e12, e23}, []int{1, 2}, map[string][]int{"S01E01-E02": {1}, "S01E02-E03": {2, 3}}},
	} {
		for _, how := range []string{"by slot", "by season and episode", "watched folder"} {
			t.Run(what+" "+how, func(t *testing.T) {
				w := showSetup(t, nil)
				ctx := context.Background()
				drop := t.TempDir()
				old := time.Now().Add(-time.Hour)
				var items []ByHandItem
				for i, name := range c.files {
					// A folder each keeps this order in a watched folder.
					p := filepath.Join(drop, string(rune('a'+i)), name)
					write(t, p, 2048)
					_ = os.Chtimes(p, old, old)
					it := ByHandItem{Path: p, SlotID: w.slots[c.picks[i]], Replace: true}
					if how == "by season and episode" {
						it.SlotID, it.Season, it.Episode = 0, ptr(1), ptr(c.picks[i])
						if err := w.s.Read().QueryRow("SELECT id FROM titles").Scan(&it.TitleID); err != nil {
							t.Fatal(err)
						}
					}
					items = append(items, it)
				}
				if _, err := SaveWatchFolders(ctx, w.s, []string{drop}, domain.System); err != nil {
					t.Fatal(err)
				}
				im := &Importer{Store: w.s}
				if how == "watched folder" {
					if err := im.WatchPass(ctx); err != nil {
						t.Fatal(err)
					}
				} else {
					res, err := im.ImportByHand(ctx, items, domain.System)
					if err != nil || res[0].Outcome != "placed" || res[1].Outcome != "placed" {
						t.Fatalf("%v %+v", err, res)
					}
				}
				for label, eps := range c.want {
					var want []int64
					for _, n := range eps {
						want = append(want, w.slots[n])
					}
					sl := w.slot(t, eps[0])
					if sl.FileID == nil {
						t.Fatalf("episode %d has no file", eps[0])
					}
					f := w.file(t, *sl.FileID)
					slices.Sort(f.SlotIDs)
					if !slices.Equal(f.SlotIDs, want) || !strings.Contains(f.RelativePath, " - "+label+" - ") {
						t.Errorf("%s fills %v, want %s for %v", f.RelativePath, f.SlotIDs, label, want)
					}
				}
			})
		}
	}
}

// A failed record takes the new file away again and puts the old one back.
func TestByHandDoubleRecordFails(t *testing.T) {
	const oldRel = "Copper Valley (2025)/Season 1/Copper.Valley.S01E01.720p.HDTV.H264-OLD.mkv"
	w := showSetup(t, nil)
	ctx := context.Background()
	write(t, filepath.Join(w.lib, filepath.FromSlash(oldRel)), 4096)
	w.addCopy(t, 1, oldRel)
	a, b := w.slot(t, 1), w.slot(t, 2)
	drop := t.TempDir()
	p := filepath.Join(drop, "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv")
	write(t, p, 2048)
	if _, err := SaveWatchFolders(ctx, w.s, []string{drop}, domain.System); err != nil {
		t.Fatal(err)
	}
	// The import row is the last one written, after both episodes.
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("CREATE TRIGGER fail_import BEFORE INSERT ON imports BEGIN SELECT RAISE(ABORT, 'disk full'); END")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	res, err := (&Importer{Store: w.s}).ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: w.slots[1], Replace: true, Mode: "move"}}, domain.System)
	if err != nil || res[0].Outcome != "failed" {
		t.Fatalf("%v %+v", err, res)
	}
	if !reflect.DeepEqual(w.slot(t, 1), a) || !reflect.DeepEqual(w.slot(t, 2), b) {
		t.Errorf("an episode changed: %+v %+v", w.slot(t, 1), w.slot(t, 2))
	}
	if _, err := os.Stat(res[0].Target); !os.IsNotExist(err) {
		t.Errorf("the new file stayed: %v", err)
	}
	for _, f := range []string{p, filepath.Join(w.lib, filepath.FromSlash(oldRel))} {
		if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
	}
}

// Three episodes, specials, running numbers and a second Version.
func TestByHandDoubleOtherNumbering(t *testing.T) {
	ctx := context.Background()
	place := func(t *testing.T, w showWorld, file string, slot int64, want []int64) {
		t.Helper()
		drop := t.TempDir()
		p := filepath.Join(drop, file)
		write(t, p, 2048)
		if _, err := SaveWatchFolders(ctx, w.s, []string{drop}, domain.System); err != nil {
			t.Fatal(err)
		}
		res, err := (&Importer{Store: w.s}).ImportByHand(ctx, []ByHandItem{{Path: p, SlotID: slot}}, domain.System)
		if err != nil || res[0].Outcome != "placed" {
			t.Fatalf("%v %+v", err, res)
		}
		f := w.file(t, res[0].FileID)
		slices.Sort(f.SlotIDs)
		if !slices.Equal(f.SlotIDs, want) {
			t.Errorf("%s fills %v, want %v", f.RelativePath, f.SlotIDs, want)
		}
	}
	change := func(t *testing.T, w showWorld, q string) {
		t.Helper()
		if err := w.s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(q)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("three episodes", func(t *testing.T) {
		w := showSetup(t, nil)
		place(t, w, "Copper.Valley.S01E01E02E03.1080p.WEB.H264-HOLYARRS.mkv", w.slots[2], []int64{w.slots[1], w.slots[2], w.slots[3]})
	})
	t.Run("specials", func(t *testing.T) {
		w := showSetup(t, nil)
		change(t, w, "UPDATE items SET numbers = json_set(numbers, '$.season', 0)")
		place(t, w, "Copper.Valley.S00E01E02.1080p.WEB.H264-HOLYARRS.mkv", w.slots[1], []int64{w.slots[1], w.slots[2]})
	})
	t.Run("running numbers", func(t *testing.T) {
		w := showSetup(t, nil)
		change(t, w, "UPDATE items SET numbers = json_set(numbers, '$.absolute', json_extract(numbers, '$.episode'))")
		place(t, w, "[Grp] Copper Valley - 01-02 [1080p].mkv", w.slots[1], []int64{w.slots[1], w.slots[2]})
	})
	t.Run("second Version", func(t *testing.T) {
		w := showSetup(t, nil)
		change(t, w, `INSERT INTO versions (title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, keep_up_to_date, created_at, created_by, updated_at, updated_by)
			SELECT title_id, 'Second', pick_rules_id, library_folder_id, 'Copper Valley second', 0, 1, created_at, created_by, updated_at, updated_by FROM versions`)
		change(t, w, `INSERT INTO slots (item_id, version_id, state, created_at, created_by, updated_at, updated_by)
			SELECT s.item_id, v.id, 'wanted', s.created_at, s.created_by, s.updated_at, s.updated_by FROM slots s JOIN versions v ON v.is_main = 0`)
		var second []int64
		for n := 1; n <= 2; n++ {
			var id int64
			if err := w.s.Read().QueryRow("SELECT id FROM slots WHERE id != ?1 AND item_id = (SELECT item_id FROM slots WHERE id = ?1)", w.slots[n]).Scan(&id); err != nil {
				t.Fatal(err)
			}
			second = append(second, id)
		}
		place(t, w, "Copper.Valley.S01E01E02.1080p.WEB.H264-HOLYARRS.mkv", second[0], second)
		if w.slot(t, 1).FileID != nil || w.slot(t, 2).FileID != nil {
			t.Error("the main Version got a file")
		}
	})
}
