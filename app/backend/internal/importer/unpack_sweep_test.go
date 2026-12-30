package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestSweepOrphanUnpacksCleansEndedAndKeepsWaiting(t *testing.T) {
	ctx := context.Background()
	extra := "Copper.Valley.S01E05.1080p.WEB.H264-HOLYARRS.mkv"
	w := showSetup(t, []int{1, 2})
	zipDownload(t, w.s, w.dl, w.dlID, ep(1), ep(2), extra)
	im := &Importer{Store: w.s, SavePath: w.dl, Check: handsBack(t)}
	imp, err := im.Import(ctx, w.dlID, false, domain.System)
	if err != nil || imp.State != "partly_done" {
		t.Fatalf("import %+v err %v", imp, err)
	}
	unpackDir := filepath.Join(w.dl, unpackName(w.dlID))
	if !exists(unpackDir) {
		t.Fatalf("expected kept unpack dir %s to exist", unpackDir)
	}

	// While the unmatched extra still waits for a person, SweepCutOff keeps the unpack.
	if err := im.SweepCutOff(ctx); err != nil {
		t.Fatalf("SweepCutOff while waiting: %v", err)
	}
	if !exists(unpackDir) {
		t.Fatalf("SweepCutOff removed unpack dir %s while unmatched file still waited", unpackDir)
	}

	// Once the download is marked cleaned (e.g., removed), SweepCutOff removes it.
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE downloads SET state = 'cleaned' WHERE id = ?`, w.dlID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := im.SweepCutOff(ctx); err != nil {
		t.Fatalf("SweepCutOff after cleaned: %v", err)
	}
	if exists(unpackDir) {
		t.Fatalf("expected unpack dir %s to be removed after download cleaned", unpackDir)
	}
}

func TestDropSettledUnpackRemovesRejectedAndRespectsActiveUnpack(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1})
	unpackDir := filepath.Join(w.dl, unpackName(w.dlID))
	if err := os.MkdirAll(filepath.Join(unpackDir, "set0"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(unpackDir, "set0", ep(1)), 512)

	// Mark slot waiting in Review (needs_a_decision) with active_download_id = w.dlID.
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE downloads SET state = 'finished', save_path = ? WHERE id = ?`, w.dl, w.dlID); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE slots SET state = 'needs_a_decision', active_download_id = ? WHERE id = ?`, w.dlID, w.slots[1])
		return err
	}); err != nil {
		t.Fatal(err)
	}

	im := &Importer{Store: w.s, SavePath: w.dl}
	// Still waiting in Review -> must stay.
	im.DropSettledUnpack(ctx, w.dlID)
	if !exists(unpackDir) {
		t.Fatalf("DropSettledUnpack removed unpack dir while slot still waited in Review")
	}

	// Simulate user turning down / stopping: slot leaves needs_a_decision and clears active_download_id.
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE slots SET state = 'wanted', active_download_id = NULL WHERE id = ?`, w.slots[1])
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Guard active unpack in progress: must NOT delete while unpacking map has entry.
	unpacking.Store(w.dlID, unpackWork{dir: unpackDir})
	im.DropSettledUnpack(ctx, w.dlID)
	unpacking.Delete(w.dlID)
	if !exists(unpackDir) {
		t.Fatalf("DropSettledUnpack removed unpack dir while unpack was active")
	}

	// Now inactive and settled -> removed.
	im.DropSettledUnpack(ctx, w.dlID)
	if exists(unpackDir) {
		t.Fatalf("expected unpack dir %s to be removed once slot left Review", unpackDir)
	}
}

func TestSweepOrphanUnpacksCleansDeletedDownloadFromPlan(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1})
	unpackDir := filepath.Join(w.dl, unpackName(w.dlID))
	src := filepath.Join(unpackDir, "set0", ep(1))
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, src, 512)

	// Record an import referencing the unpack dir, then delete the download row (ON DELETE SET NULL).
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		imp := &mediafiles.Import{
			DownloadID: &w.dlID,
			FromPath:   w.dl,
			Kind:       "show",
			Mode:       "auto",
			State:      "partly_done",
			Plan:       []mediafiles.PlanStep{{SourceFile: src, Unmatched: true}},
		}
		if _, err := database.Insert(tx, "imports", imp, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM downloads WHERE id = ?`, w.dlID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	im := &Importer{Store: w.s, SavePath: w.dl}
	if err := im.SweepCutOff(ctx); err != nil {
		t.Fatalf("SweepCutOff: %v", err)
	}
	if exists(unpackDir) {
		t.Fatalf("expected orphan unpack dir %s to be removed when download row is gone", unpackDir)
	}
}
