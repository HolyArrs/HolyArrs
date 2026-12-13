package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestCheckDiskFindsAndFixesStaleRecords(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	adoptTree(t, lf.Path)
	svc := &Service{Store: s, Metadata: adoptTMDB}
	if _, err := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: "Dune - Part Two (2024)", TMDB: "693134"}, {Folder: "Heat (1995) {tmdb-949}", TMDB: "949"}}, domain.System); err != nil {
		t.Fatal(err)
	}
	count := func(q string) (n int) {
		t.Helper()
		if err := s.Read().QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	files := count("SELECT count(*) FROM files")
	if err := os.RemoveAll(filepath.Join(lf.Path, "Dune - Part Two (2024)")); err != nil {
		t.Fatal(err)
	}

	r, err := svc.CheckDisk(ctx, lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.GoneN == 0 || r.TitlesN != 1 || r.BackN != 0 || r.Empty || r.Reason != "" {
		t.Fatalf("report: %+v", r)
	}
	if count("SELECT count(*) FROM files WHERE state = 'missing'") != 0 {
		t.Fatal("a check changed records")
	}

	var ids []int64
	for _, e := range r.Gone {
		ids = append(ids, e.FileID)
	}
	res, err := svc.FixDisk(ctx, lf.ID, DiskFix{Missing: ids, Present: ids}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if res.Missing != len(ids) || res.Present != 0 || res.Skipped != len(ids) {
		t.Fatalf("fix: %+v", res)
	}
	if count("SELECT count(*) FROM files") != files {
		t.Fatal("a fix deleted records")
	}

	// The title with nothing on disk stays listed until the owner removes it.
	if r, err = svc.CheckDisk(ctx, lf.ID); err != nil || r.GoneN != 0 || r.TitlesN != 1 {
		t.Fatalf("after fix: %+v, %v", r, err)
	}
}

func TestCheckDiskEmptyAndMissingFolder(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	adoptTree(t, lf.Path)
	svc := &Service{Store: s, Metadata: adoptTMDB}
	if _, err := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: "Heat (1995) {tmdb-949}", TMDB: "949"}}, domain.System); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(lf.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if err := os.RemoveAll(filepath.Join(lf.Path, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	r, err := svc.CheckDisk(ctx, lf.ID)
	if err != nil || !r.Empty || r.GoneN == 0 {
		t.Fatalf("empty: %+v, %v", r, err)
	}
	fix := DiskFix{Missing: []int64{r.Gone[0].FileID}}
	if _, err := svc.FixDisk(ctx, lf.ID, fix, domain.System); !errors.Is(err, ErrFolderEmpty) {
		t.Fatalf("unconfirmed empty folder: %v", err)
	}
	fix.FolderEmpty = true
	if res, err := svc.FixDisk(ctx, lf.ID, fix, domain.System); err != nil || res.Missing != 1 {
		t.Fatalf("confirmed: %+v, %v", res, err)
	}

	if err := os.Remove(lf.Path); err != nil {
		t.Fatal(err)
	}
	if r, err = svc.CheckDisk(ctx, lf.ID); err != nil || r.Reason == "" || r.Checked != 0 || r.TitlesN != 0 {
		t.Fatalf("folder gone: %+v, %v", r, err)
	}
}
