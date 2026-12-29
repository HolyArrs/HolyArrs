package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func packedShowWorld(t *testing.T) showWorld {
	t.Helper()
	w := showSetup(t, []int{1})
	rarFiles := packedMovie(t)
	var seen []domain.SeenFile
	for rel, b := range rarFiles {
		dst := filepath.Join(w.dl, packName, filepath.Base(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, domain.SeenFile{Name: packName + "/" + filepath.Base(rel), Size: int64(len(b))})
	}
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		var d domain.Download
		if err := database.Get(context.Background(), tx, "downloads", w.dlID, &d); err != nil {
			return err
		}
		d.FilesSeen = seen
		return database.Update(tx, "downloads", &d, domain.System)
	}); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestShowUnpackLeavesTheFilesFree(t *testing.T) {
	for _, c := range []struct {
		name  string
		moved bool
		query string
	}{
		{"nothing changed", false, ""},
		{"path of the Library folder", true, "UPDATE library_folders SET path = ?"},
		{"folder of the show", true, "UPDATE versions SET folder_name = ?"},
		{"look only", true, "UPDATE library_folders SET look_only = (? != '')"},
		{"show removed during unpack", true, "UPDATE titles SET state = 'removed'"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeDisk(t, 10<<30)
			w := packedShowWorld(t)
			newLib, ctx := mediaTemp(t), context.Background()
			value := newLib
			if c.name == "folder of the show" {
				value = "Copper Valley S2"
			}
			real, tries := extractCompressed, 0
			t.Cleanup(func() { extractCompressed = real })
			extractCompressed = func(ctx context.Context, first, dest string, limit int64) error {
				if tries++; tries == 1 {
					wait, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					unlock, err := w.s.LockFilesCtx(wait)
					if err != nil {
						t.Fatal("the files are held while the show archive is unpacked")
					}
					defer unlock()
					if c.query != "" {
						var err error
						if c.name == "show removed during unpack" {
							err = w.s.Write(ctx, func(tx *sql.Tx) error { _, e := tx.Exec(c.query); return e })
						} else {
							err = w.s.Write(ctx, func(tx *sql.Tx) error { _, e := tx.Exec(c.query, value); return e })
						}
						if err != nil {
							t.Fatal(err)
						}
					}
				}
				return real(ctx, first, dest, limit)
			}
			im := &Importer{Store: w.s}
			_, err := im.Import(ctx, w.dlID, false, domain.System)
			if c.moved && !errors.Is(err, errChangedDuringUnpack) {
				t.Fatalf("expected errChangedDuringUnpack, got: %v", err)
			}
			if !c.moved && err != nil {
				// The extracted movie filename may not match episode S01E01; we only care that
				// the global file lock was released during extractCompressed.
				if errors.Is(err, errChangedDuringUnpack) {
					t.Fatalf("unexpected errChangedDuringUnpack: %v", err)
				}
			}
			if tries == 0 {
				t.Fatal("extractCompressed was never called")
			}
			if c.moved {
				if entries, _ := os.ReadDir(w.lib); len(entries) > 0 {
					t.Fatalf("%d entries in the old place", len(entries))
				}
			}
			_ = fmt.Sprintf("%s", mediafiles.SlotRemoved)
		})
	}
}

func TestShowUnpackConcurrentSameDownloadNoDeadlock(t *testing.T) {
	fakeDisk(t, 10<<30)
	w := packedShowWorld(t)
	real := extractCompressed
	t.Cleanup(func() { extractCompressed = real })
	extractCompressed = func(ctx context.Context, first, dest string, limit int64) error {
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		unlock, err := w.s.LockFilesCtx(wait)
		if err != nil {
			return fmt.Errorf("files locked during unpack: %w", err)
		}
		unlock()
		return real(ctx, first, dest, limit)
	}
	im := &Importer{Store: w.s}
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := im.Import(context.Background(), w.dlID, false, domain.System)
			errs <- err
		}()
	}
	for range 2 {
		select {
		case err := <-errs:
			if errors.Is(err, errChangedDuringUnpack) {
				t.Fatalf("unexpected errChangedDuringUnpack: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("deadlock between concurrent same-download imports")
		}
	}
}

func TestShowCutOffKeepsTheFilesToItself(t *testing.T) {
	fakeDisk(t, 10<<30)
	w := packedShowWorld(t)
	// Place a present main file whose path is missing on disk so copyAside returns true.
	if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "files", &mediafiles.File{
			VersionID: w.vID, SlotIDs: []int64{w.slots[1]}, RelativePath: "Copper Valley (2025)/missing.mkv",
			Role: "main", State: "present", Origin: "found", PlacedBy: "copy", Size: 100, AddedAt: time.Now(),
		}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(w.lib, HoldingDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.lib, HoldingDir, "missing.mkv.1234.held"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	real, tries := extractCompressed, 0
	t.Cleanup(func() { extractCompressed = real })
	extractCompressed = func(ctx context.Context, first, dest string, limit int64) error {
		tries++
		wait, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		defer cancel()
		unlock, err := w.s.LockFilesCtx(wait)
		if err == nil {
			unlock()
			t.Fatal("expected global file lock to remain held when copyAside is true")
		}
		return real(ctx, first, dest, limit)
	}
	_, _ = (&Importer{Store: w.s}).Import(context.Background(), w.dlID, false, domain.System)
	if tries == 0 {
		t.Fatal("extractCompressed was never called")
	}
}
