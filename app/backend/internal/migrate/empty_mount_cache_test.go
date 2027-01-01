package migrate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestOtherDriveSkippedWhenTitleFolderExists(t *testing.T) {
	m := newMountLab(t, "movie")
	m.addFolder(t)
	p := m.plan(t)
	var haveItem Item
	for _, g := range p.Groups {
		for _, it := range g.Items {
			if it.Key == m.have {
				haveItem = it
			}
		}
	}
	if haveItem.Key == "" {
		t.Fatalf("missing item %s in plan", m.have)
	}
	r := &run{m: m.mv, ctx: context.Background(), dry: true}
	r.folderGroup(p)
	if res, d := r.title(haveItem); res != ResAdopt {
		t.Fatalf("title: %s %q, want %s", res, d, ResAdopt)
	}
	if n := len(r.mountChecks.otherDrive); n != 0 {
		t.Fatalf("otherDrive called %d times for a title whose folder exists, want 0", n)
	}
}

func TestOtherDriveCachedWithinTTLAndRefreshesAfterExpiry(t *testing.T) {
	m := newMountLab(t, "movie")
	m.addFolder(t)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	m.mv.Now = func() time.Time { return now }

	var lf mediafiles.LibraryFolder
	if err := m.st.Read().QueryRow("SELECT id FROM library_folders WHERE path = ?", filepath.Clean(m.dir)).Scan(&lf.ID); err != nil {
		t.Fatal(err)
	}
	r := &run{m: m.mv, ctx: context.Background(), dry: true}
	if got := r.otherDrive(lf.ID); got != "" {
		t.Fatalf("healthy folder: got %q, want empty", got)
	}
	// Unmount the folder and check again within TTL: cache returns healthy.
	unmount(t, m.dir)
	now = now.Add(folderCheckTTL / 2)
	if got := r.otherDrive(lf.ID); got != "" {
		t.Fatalf("within TTL: got %q, want cached empty", got)
	}
	// Advance past TTL: cache expires and re-probes.
	now = now.Add(folderCheckTTL)
	if got := r.otherDrive(lf.ID); got == "" {
		t.Fatalf("after TTL expiry: got empty, want unmounted folder path")
	}
}

func TestFolderThereCachedWithinTTLAndRefreshesAfterExpiry(t *testing.T) {
	m := newMountLab(t, "movie")
	m.addFolder(t)
	ctx := context.Background()
	c := &parts.Control{Store: m.st, Reg: jobs.NewRegistry()}
	if err := c.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := parts.SetHandsOff(ctx, m.st, c, true, domain.System); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	m.mv.Now = func() time.Time { return now }

	var lfID int64
	if err := m.st.Read().QueryRow("SELECT id FROM library_folders WHERE path = ?", filepath.Clean(m.dir)).Scan(&lfID); err != nil {
		t.Fatal(err)
	}
	r := &run{m: m.mv, ctx: ctx, dry: true}
	if err := r.folderThere(lfID); err != nil {
		t.Fatalf("healthy folder: %v", err)
	}
	if err := os.RemoveAll(m.dir); err != nil {
		t.Fatal(err)
	}
	now = now.Add(folderCheckTTL / 2)
	if err := r.folderThere(lfID); err != nil {
		t.Fatalf("within TTL: got %v, want cached nil", err)
	}
	now = now.Add(folderCheckTTL)
	var fe *library.FolderError
	if err := r.folderThere(lfID); !errors.As(err, &fe) {
		t.Fatalf("after TTL expiry: got %v, want *library.FolderError", err)
	}
}

func BenchmarkOtherDrivePerTitle(b *testing.B) {
	ctx := context.Background()
	tmp := b.TempDir()
	st, err := database.Open(filepath.Join(tmp, "test.db"), database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = st.Close() })
	dir := filepath.Join(tmp, "movies")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	lf, err := library.AddFolder(ctx, st, library.FolderInput{Path: dir, Kind: "movie"}, nil, domain.System)
	if err != nil {
		b.Fatal(err)
	}
	mv := &Mover{Store: st}
	r := &run{m: mv, ctx: ctx, dry: true}

	b.Run("uncached_200_titles", func(b *testing.B) {
		for range b.N {
			for range 200 {
				r.mountChecks.otherDrive = nil
				_ = r.otherDrive(lf.ID)
			}
		}
	})
	b.Run("cached_200_titles", func(b *testing.B) {
		r.mountChecks.otherDrive = nil
		for range b.N {
			for range 200 {
				_ = r.otherDrive(lf.ID)
			}
		}
	})
}
