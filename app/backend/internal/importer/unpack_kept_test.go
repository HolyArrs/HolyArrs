package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	extraFive = "Copper.Valley.S01E05.1080p.WEB.H264-HOLYARRS.mkv"
	extraSix  = "Copper.Valley.S01E06.1080p.WEB.H264-HOLYARRS.mkv"
)

// zipFiles makes zips, by path in the download, the only files of a download.
func zipFiles(t *testing.T, s *database.Store, dl string, id int64, zips map[string][]string) {
	t.Helper()
	fakeDisk(t, 10<<30)
	var seen []domain.SeenFile
	for name, files := range zips {
		b := zipOf(t, files...)
		p := filepath.Join(dl, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * earlyQuiet)
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, domain.SeenFile{Name: name, Size: int64(len(b)), Progress: 1, Priority: 1})
	}
	reportSeen(t, s, id, "finished", seen)
}

func reportSeen(t *testing.T, s *database.Store, id int64, state string, seen []domain.SeenFile) {
	t.Helper()
	b, err := json.Marshal(seen)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE downloads SET files_seen = ?, state = ? WHERE id = ?", string(b), state, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// waitingFiles are the files of an import's plan with these names.
func waitingFiles(t *testing.T, imp *mediafiles.Import, names ...string) []string {
	t.Helper()
	var out []string
	for _, n := range names {
		i := slices.IndexFunc(imp.Plan, func(st mediafiles.PlanStep) bool { return filepath.Base(st.SourceFile) == n })
		if i < 0 {
			t.Fatalf("%s is not in the plan: %+v", n, imp.Plan)
		}
		if !exists(imp.Plan[i].SourceFile) {
			t.Fatalf("%s waits for a person, but it is gone", n)
		}
		out = append(out, imp.Plan[i].SourceFile)
	}
	return out
}

func placeByHand(t *testing.T, im *Importer, path string, slot int64) {
	t.Helper()
	rs, err := im.ImportByHand(context.Background(), []ByHandItem{{Path: path, SlotID: slot}}, domain.System)
	if err != nil || len(rs) != 1 || rs[0].Outcome != "placed" {
		t.Fatalf("by hand %+v %v", rs, err)
	}
}

// A packed pack's videos no episode fits stay until the last one is placed,
// wherever in the download the archive lies.
func TestPackedPackKeepsVideosThatWait(t *testing.T) {
	for name, c := range map[string]struct {
		zip    string
		extras []string
	}{
		"one video":             {packName + "/packed.zip", []string{extraFive}},
		"two videos":            {packName + "/packed.zip", []string{extraFive, extraSix}},
		"archive deeper inside": {packName + "/Season 1/Disc 1/packed.zip", []string{extraFive}},
	} {
		t.Run(name, func(t *testing.T) {
			w := showSetup(t, []int{1, 2})
			zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{c.zip: append([]string{ep(1), ep(2)}, c.extras...)})
			im := &Importer{Store: w.s, OnImported: func(context.Context, int64) {}}
			imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
			if err != nil || imp.State != "partly_done" {
				t.Fatalf("import %+v err %v", imp, err)
			}
			left := waitingFiles(t, imp, c.extras...)
			for i, p := range left {
				if !exists(p) {
					t.Fatalf("%s went with the one before it", p)
				}
				placeByHand(t, im, p, w.slots[3+i])
			}
			noLeftovers(t, w.dl)
			if !exists(filepath.Join(w.dl, filepath.FromSlash(c.zip))) {
				t.Fatal("the archive went too")
			}
		})
	}
}

// Import files by hand opens where the waiting video is, which may be beside
// the download's own folder, and on that folder again once it is placed.
func TestReviewFolderHoldsTheWaitingVideo(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1, 2})
	zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{packName + "/packed.zip": {ep(1), ep(2), extraFive}})
	im := &Importer{Store: w.s, OnImported: func(context.Context, int64) {}}
	imp, err := im.Import(ctx, w.dlID, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	p := waitingFiles(t, imp, extraFive)[0]
	sc, err := im.ScanByHand(ctx, im.ReviewFolder(ctx, w.dlID))
	if err != nil || !slices.ContainsFunc(sc.Files, func(f ByHandFile) bool { return f.Path == p }) {
		t.Fatalf("scan %+v err %v, want %s", sc, err, p)
	}
	if _, err := im.ScanByHand(ctx, w.dl); !refusedPlace(t, err) {
		t.Fatalf("the whole save folder may be read: %v", err)
	}
	placeByHand(t, im, p, w.slots[3])
	if got := im.ReviewFolder(ctx, w.dlID); got != filepath.Join(w.dl, packName) {
		t.Fatalf("review folder %q after the last video was placed", got)
	}
}

// An archive that arrives after an early import is unpacked too: a copy kept
// from the first would be used again without it.
func TestEarlyPackedImportKeepsNoUnpack(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1, 2})
	first, second := packName+"/one.zip", packName+"/two.zip"
	zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{first: {ep(1), extraFive}, second: {ep(2)}})
	setFakeGroup(t, w.s, "links", SettingPackEpisodes, "true")
	reportSeen(t, w.s, w.dlID, "downloading", []domain.SeenFile{{Name: first, Size: 1, Progress: 1, Priority: 1}, {Name: second, Size: 1, Progress: 0.5, Priority: 1}})
	im := &Importer{Store: w.s}
	if imp, err := im.Import(ctx, w.dlID, false, domain.System); err != nil || !isPlaced(w.slot(t, 1)) {
		t.Fatalf("early import %+v %v", imp, err)
	}
	noLeftovers(t, w.dl)
	reportSeen(t, w.s, w.dlID, "finished", []domain.SeenFile{{Name: first, Size: 1, Progress: 1, Priority: 1}, {Name: second, Size: 1, Progress: 1, Priority: 1}})
	imp, err := im.Import(ctx, w.dlID, false, domain.System)
	if err != nil || !isPlaced(w.slot(t, 2)) {
		t.Fatalf("whole import %+v %v", imp, err)
	}
	waitingFiles(t, imp, extraFive)
}

func setFakeGroup(t *testing.T, s *database.Store, grp, key, value string) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT OR REPLACE INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES (?, ?, ?, '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')", grp, key, value)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// With nothing waiting, or only a bonus track beside a whole album, the
// unpacked copy goes with the import.
func TestPackedImportLeavesNoUnpack(t *testing.T) {
	t.Run("show", func(t *testing.T) {
		w := showSetup(t, []int{1, 2})
		zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{packName + "/packed.zip": {ep(1), ep(2)}})
		imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
		if err != nil || imp.State != "done" {
			t.Fatalf("import %+v err %v", imp, err)
		}
		noLeftovers(t, w.dl)
	})
	t.Run("album with a bonus track", func(t *testing.T) {
		w := albumSetup(t, 1)
		zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{albumRel + "/packed.zip": {"01 - Dawn.flac", "02 - Glass River.flac", "03 - Night Train.flac", "09 - Hidden.flac"}})
		imp, err := (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
		if err != nil || imp.State != "done" {
			t.Fatalf("import %+v err %v", imp, err)
		}
		noLeftovers(t, w.dl)
	})
}

// A song HolyArrs could not tell may be the track that is missing: it stays
// until the album is whole, whatever other songs are left then.
func TestPackedAlbumKeepsASongThatMayBeTheMissingTrack(t *testing.T) {
	w := albumSetup(t, 1)
	zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{albumRel + "/packed.zip": {"01 - Dawn.flac", "02 - Glass River.flac", "Untitled.flac", "09 - Hidden.flac"}})
	im := &Importer{Store: w.s, OnImported: func(context.Context, int64) {}}
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "partly_done" {
		t.Fatalf("import %+v err %v", imp, err)
	}
	placeByHand(t, im, waitingFiles(t, imp, "Untitled.flac")[0], w.slots[2])
	noLeftovers(t, w.dl)
}

// An episode the pack never held is looked for elsewhere: it does not hold the
// unpacked copy once the last video in it is placed.
func TestPackedPackWithoutAnEpisodeDropsTheUnpack(t *testing.T) {
	w := showSetup(t, []int{1, 2, 3})
	zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{packName + "/packed.zip": {ep(1), ep(2), extraFive}})
	im := &Importer{Store: w.s, OnImported: func(context.Context, int64) {}}
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "partly_done" {
		t.Fatalf("import %+v err %v", imp, err)
	}
	placeByHand(t, im, waitingFiles(t, imp, extraFive)[0], w.slots[4])
	noLeftovers(t, w.dl)
}

// A video that could not be placed from the unpacked copy stays in it while
// another one is placed by hand.
func TestKeptUnpackStaysForAVideoThatFailed(t *testing.T) {
	w := showSetup(t, []int{1, 2})
	zipFiles(t, w.s, w.dl, w.dlID, map[string][]string{packName + "/packed.zip": {ep(1), ep(2), extraFive}})
	n := 0
	place := func(src, dst string) error {
		if n++; n == 2 {
			return errors.New("no")
		}
		return os.Link(src, dst)
	}
	im := &Importer{Store: w.s, OnImported: func(context.Context, int64) {}, Ops: Ops{Link: place, Copy: func(string, string) error { return errors.New("no") }}}
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "partly_done" {
		t.Fatalf("import %+v err %v", imp, err)
	}
	failed := slices.IndexFunc(imp.Result, func(r mediafiles.PlaceResult) bool { return r.Outcome == "failed" })
	if failed < 0 {
		t.Fatalf("no video failed: %+v", imp.Result)
	}
	placeByHand(t, im, waitingFiles(t, imp, extraFive)[0], w.slots[3])
	if !exists(imp.Plan[failed].SourceFile) {
		t.Fatal("the video that failed went with the other one")
	}
}
