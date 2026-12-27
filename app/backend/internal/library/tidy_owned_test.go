package library

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A movie the Library has stays put in a collection folder, with its
// subtitle and .nfo, whether its file is present or marked missing; the
// loose movies next to it still move.
func TestTidyLeavesLibraryMoviesInACollectionFolder(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	at := func(rel string) string { return filepath.Join(lf.Path, filepath.FromSlash(rel)) }
	owned := "Marvel/Dune Part Two (2024).mkv"
	for _, rel := range []string{owned, "Marvel/Dune Part Two (2024).en.srt", "Marvel/Dune Part Two (2024).nfo",
		"Marvel/Dune Part Two (2024)-trailer.mp4", "Marvel/Dune Part Two (2024) cd2.mkv", "Marvel/Dune.Part.Two.2024.2160p.mkv",
		"Marvel/Alien (1979).mkv", "Marvel/Alien (1979).en.srt", "Marvel/Heat (1995).mkv"} {
		writeFile(t, at(rel), rel)
	}
	if _, err := AddMovie(ctx, s, dune, AddOptions{LibraryFolderID: lf.ID, Adopt: &Adoption{FolderName: "Marvel", SharedFolder: true, File: owned, Size: 1}}, nil, now, domain.System); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"present", "missing"} {
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE files SET state = ?", state)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		p, err := PlanTidy(ctx, s.Read(), lf.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Moves) != 2 || len(p.Blocked) != 0 || p.Moves[0].Year == 2024 || p.Moves[1].Year == 2024 {
			t.Fatalf("%s: plan %+v", state, p.Moves)
		}
	}
	p, _ := PlanTidy(ctx, s.Read(), lf.ID)
	if res, err := ApplyTidy(ctx, s, lf.ID, p.Hash, domain.System); err != nil || res.Moved != 3 || len(res.Failed) != 0 {
		t.Fatalf("apply %+v %v", res, err)
	}
	for _, rel := range []string{owned, "Marvel/Dune Part Two (2024).en.srt", "Marvel/Dune Part Two (2024).nfo",
		"Marvel/Dune Part Two (2024)-trailer.mp4", "Marvel/Dune Part Two (2024) cd2.mkv", "Marvel/Dune.Part.Two.2024.2160p.mkv"} {
		if !exists(at(rel)) {
			t.Fatalf("%s moved", rel)
		}
	}
}

// Another file of the Library's movie with the same name stays too, with the
// files named after both, also while the Library's own file is marked missing.
func TestTidyLeavesAnotherCopyOfALibraryMovie(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	at := func(rel string) string { return filepath.Join(lf.Path, filepath.FromSlash(rel)) }
	for _, rel := range []string{"Dune Part Two (2024).mkv", "Dune Part Two (2024).nfo", "Alien (1979).mkv", "Heat (1995).mkv"} {
		writeFile(t, at("Marvel/"+rel), rel)
	}
	if _, err := AddMovie(ctx, s, dune, AddOptions{LibraryFolderID: lf.ID, Adopt: &Adoption{FolderName: "Marvel", SharedFolder: true, File: "Marvel/Dune Part Two (2024).mp4", Size: 1}}, nil, now, domain.System); err != nil {
		t.Fatal(err)
	}
	p, err := PlanTidy(ctx, s.Read(), lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Moves) != 2 {
		t.Fatalf("plan %+v", p.Moves)
	}
	for _, m := range p.Moves {
		if m.Year == 2024 || len(m.Files) != 0 {
			t.Fatalf("move %+v", m)
		}
	}
}
