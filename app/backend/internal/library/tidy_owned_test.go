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
// loose movies next to it still move and the scan counts only those.
func TestTidyLeavesLibraryMoviesInACollectionFolder(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	at := func(rel string) string { return filepath.Join(lf.Path, filepath.FromSlash(rel)) }
	owned := "Marvel/Dune Part Two (2024).mkv"
	for _, rel := range []string{owned, "Marvel/Dune Part Two (2024).en.srt", "Marvel/Dune Part Two (2024).nfo",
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
	a, err := PlanAdopt(ctx, s.Read(), adoptTMDB, lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.LooseMovies != 2 {
		t.Fatalf("loose movies %d", a.LooseMovies)
	}
	p, _ := PlanTidy(ctx, s.Read(), lf.ID)
	if res, err := ApplyTidy(ctx, s, lf.ID, p.Hash, domain.System); err != nil || res.Moved != 3 || len(res.Failed) != 0 {
		t.Fatalf("apply %+v %v", res, err)
	}
	for _, rel := range []string{owned, "Marvel/Dune Part Two (2024).en.srt", "Marvel/Dune Part Two (2024).nfo"} {
		if !exists(at(rel)) {
			t.Fatalf("%s moved", rel)
		}
	}
	if a, _ := PlanAdopt(ctx, s.Read(), adoptTMDB, lf.ID); a.LooseMovies != 0 {
		t.Fatalf("still offered: %d", a.LooseMovies)
	}
}

// A second cut with the same name is not the Library's movie: it moves, but
// the files named after both stay with the one that does.
func TestTidyLeavesSharedCompanionsWithTheLibraryCut(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	at := func(rel string) string { return filepath.Join(lf.Path, filepath.FromSlash(rel)) }
	for _, rel := range []string{"Dune Part Two (2024).mp4", "Dune Part Two (2024).mkv", "Dune Part Two (2024).en.srt", "Alien (1979).mkv"} {
		writeFile(t, at("Marvel/"+rel), rel)
	}
	if _, err := AddMovie(ctx, s, dune, AddOptions{LibraryFolderID: lf.ID, Adopt: &Adoption{FolderName: "Marvel", SharedFolder: true, File: "Marvel/Dune Part Two (2024).mp4", Size: 1}}, nil, now, domain.System); err != nil {
		t.Fatal(err)
	}
	p, err := PlanTidy(ctx, s.Read(), lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range p.Moves {
		if m.From == "Marvel/Dune Part Two (2024).mp4" || len(m.Files) != 0 {
			t.Fatalf("move %+v", m)
		}
	}
	if len(p.Moves) != 2 {
		t.Fatalf("plan %+v", p.Moves)
	}
}
