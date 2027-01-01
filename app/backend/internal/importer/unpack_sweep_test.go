package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func sweepExec(t *testing.T, w showWorld, query string, args ...any) {
	t.Helper()
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// keptUnpack puts an unpack of the download in dir and gives its path.
func keptUnpack(t *testing.T, dir string, id int64) string {
	t.Helper()
	p := filepath.Join(dir, unpackName(id))
	if err := os.MkdirAll(filepath.Join(p, "set0"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p, "set0", "a.mkv"), 512)
	return p
}

func sweep(t *testing.T, im *Importer) {
	t.Helper()
	if err := im.SweepCutOff(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// ended is a finished download that no Slot waits on, in the state given.
func ended(t *testing.T, state string) showWorld {
	t.Helper()
	w := showSetup(t, []int{1})
	sweepExec(t, w, `UPDATE downloads SET state = ?, save_path = ? WHERE id = ?`, state, w.dl, w.dlID)
	sweepExec(t, w, `UPDATE slots SET state = 'wanted', active_download_id = NULL`)
	return w
}

func TestSweepUnpacksRemovesAfterDownloadEnds(t *testing.T) {
	for _, state := range []string{"cleaned", "vanished", "failed", "finished", "seeding"} {
		t.Run(state, func(t *testing.T) {
			w := ended(t, state)
			top := keptUnpack(t, w.dl, w.dlID)
			below := keptUnpack(t, filepath.Join(w.dl, "Show [1080p]"), w.dlID)
			sweep(t, &Importer{Store: w.s})
			if exists(top) || exists(below) {
				t.Fatalf("unpack kept: top %v, below %v", exists(top), exists(below))
			}
		})
	}
}

func TestSweepUnpacksKeepsWhatIsNeeded(t *testing.T) {
	for _, state := range []string{"downloading", "importing", "needs_a_decision", "searching", "stalled"} {
		t.Run(state, func(t *testing.T) {
			w := ended(t, "finished")
			sweepExec(t, w, `UPDATE slots SET state = ?, active_download_id = ?`, state, w.dlID)
			p := keptUnpack(t, w.dl, w.dlID)
			im := &Importer{Store: w.s}
			sweep(t, im)
			if !exists(p) {
				t.Fatal("removed while a Slot waits")
			}
			// Turned down or stopped: the same app removes it on a later pass.
			sweepExec(t, w, `UPDATE slots SET state = 'wanted', active_download_id = NULL`)
			sweep(t, im)
			if exists(p) {
				t.Fatal("kept after the Slot let go")
			}
		})
	}
}

func TestSweepUnpacksKeepsUnplacedExtraUntilTitleOrDownloadGoes(t *testing.T) {
	for name, over := range map[string]string{
		"title deleted":    `UPDATE slots SET state = 'removed', active_download_id = NULL`,
		"download removed": `UPDATE downloads SET state = 'cleaned'`,
	} {
		t.Run(name, func(t *testing.T) {
			extra := "Copper.Valley.S01E05.1080p.WEB.H264-HOLYARRS.mkv"
			w := showSetup(t, []int{1, 2})
			zipDownload(t, w.s, w.dl, w.dlID, ep(1), ep(2), extra)
			im := &Importer{Store: w.s, SavePath: w.dl, Check: handsBack(t)}
			if imp, err := im.Import(context.Background(), w.dlID, false, domain.System); err != nil || imp.State != "partly_done" {
				t.Fatalf("import %+v err %v", imp, err)
			}
			p := filepath.Join(w.dl, unpackName(w.dlID))
			sweep(t, im)
			if !exists(p) {
				t.Fatal("removed while a file waits to be placed")
			}
			sweepExec(t, w, over)
			sweep(t, im)
			if exists(p) {
				t.Fatal("unpack kept")
			}
		})
	}
}

func TestSweepUnpacksTouchesNothingElse(t *testing.T) {
	w := ended(t, "cleaned")
	outside := keptUnpack(t, t.TempDir(), w.dlID)
	if err := os.Symlink(outside, filepath.Join(w.dl, unpackName(w.dlID))); err != nil {
		t.Skip("no links here:", err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(w.dl, "linked")); err != nil {
		t.Fatal(err)
	}
	unknown := keptUnpack(t, w.dl, w.dlID+1000)
	deep := keptUnpack(t, filepath.Join(w.dl, "a", "b"), w.dlID)
	like := filepath.Join(w.dl, unpackName(w.dlID)+" (copy)")
	if err := os.MkdirAll(like, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(w.dl, "sub", unpackName(w.dlID))
	write(t, file, 8)
	sweep(t, &Importer{Store: w.s})
	for _, p := range []string{outside, unknown, deep, like, file, filepath.Join(w.dl, unpackName(w.dlID))} {
		if !exists(p) {
			t.Errorf("removed %s", p)
		}
	}
}

func TestSweepUnpacksWaitsForUnpackAndFileWork(t *testing.T) {
	w := ended(t, "cleaned")
	p := keptUnpack(t, w.dl, w.dlID)
	im := &Importer{Store: w.s}
	unpacking.Store(w.dlID, unpackWork{dir: p})
	defer unpacking.Delete(w.dlID)
	sweep(t, im)
	if !exists(p) {
		t.Fatal("removed while it is unpacked")
	}
	unpacking.Delete(w.dlID)
	unlock := w.s.LockFiles()
	sweep(t, im)
	kept := exists(p)
	unlock()
	if !kept {
		t.Fatal("removed while files are worked on")
	}
	sweep(t, im)
	if exists(p) {
		t.Fatal("unpack kept")
	}
}

func TestSweepUnpacksLooksAgainForAFolderThatWasAway(t *testing.T) {
	w := ended(t, "cleaned")
	away := filepath.Join(w.dl, "share")
	sweepExec(t, w, `UPDATE downloads SET save_path = ? WHERE id = ?`, away, w.dlID)
	im := &Importer{Store: w.s}
	sweep(t, im)
	p := keptUnpack(t, away, w.dlID)
	sweep(t, im)
	if exists(p) {
		t.Fatal("never looked at again")
	}
}

func TestSweepUnpacksLeavesLinkPairs(t *testing.T) {
	w := ended(t, "cleaned")
	sweepExec(t, w, `UPDATE downloaders SET path_map = ?`, `[{"theirs":"/x","ours":"/y","link":true}]`)
	p := keptUnpack(t, w.dl, w.dlID)
	sweep(t, &Importer{Store: w.s})
	if !exists(p) {
		t.Fatal("removed from a Downloader with a link pair")
	}
}
