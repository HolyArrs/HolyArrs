package health

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// A books folder is watched like the others. While the books switch is off it
// drops out of the checks, the disks and the Doctor, a warning about it too.
func TestBooksFolderHealth(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	s := gapStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := library.AddFolder(ctx, s, library.FolderInput{Path: dir, Kind: "book"}, nil, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	seen := func() (warned, disk, doctor, counted bool) {
		t.Helper()
		e := gapEngine(s)
		cs, err := e.RunOnly(ctx, "library_folder")
		if err != nil {
			t.Fatal(err)
		}
		ds, err := libraryFolders(ctx, s.Read())
		if err != nil {
			t.Fatal(err)
		}
		fs, err := CheckFolders(ctx, s.Read(), "", 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		in, err := (&StatusHandlers{Store: s, Engine: e}).statusInput(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(cs, func(c domain.HealthCheck) bool { return c.Key == "library_folder:1" && c.State == Error }), len(ds) == 1, len(fs) == 1, *in.Folders == 1
	}
	if warned, disk, doctor, counted := seen(); !warned || !disk || !doctor || !counted {
		t.Fatalf("on: warned %v disk %v doctor %v counted %v", warned, disk, doctor, counted)
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	if warned, disk, doctor, counted := seen(); warned || disk || doctor || counted {
		t.Fatalf("off: warned %v disk %v doctor %v counted %v", warned, disk, doctor, counted)
	}
}
