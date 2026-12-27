package library

import (
	"context"
	"database/sql"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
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

// The import page offers Tidy only for the movies it would move: one the
// Library has is not counted, and with nothing left the offer is gone.
func TestLooseMoviesLeavesOutLibraryMovies(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	at := func(rel string) string { return filepath.Join(lf.Path, filepath.FromSlash(rel)) }
	// Marvel was imported as the folder of its one movie; more came later.
	owned := "Marvel/Dune Part Two (2024).mkv"
	writeFile(t, at(owned), "d")
	if _, err := AddMovie(ctx, s, dune, AddOptions{LibraryFolderID: lf.ID, Adopt: &Adoption{FolderName: "Marvel", File: owned, Size: 1}}, nil, now, domain.System); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		a, err := PlanAdopt(ctx, s.Read(), adoptTMDB, lf.ID)
		if err != nil {
			t.Fatal(err)
		}
		p, err := PlanTidy(ctx, s.Read(), lf.ID)
		if err != nil || a.LooseMovies != want || len(p.Moves) != want {
			t.Fatalf("offered %d, would move %+v, want %d (%v)", a.LooseMovies, p.Moves, want, err)
		}
	}
	writeFile(t, at("Marvel/Alien (1979).mkv"), "a")
	writeFile(t, at("Marvel/Heat (1995).mkv"), "h")
	check(2)
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, slot_ids, size)
			SELECT created_at, created_by, updated_at, updated_by, version_id, 'Marvel/' || n.column1, '[]', 1 FROM files, (VALUES ('Alien (1979).mkv'), ('Heat (1995).mkv')) n`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check(0)
}

// A name with an accent is the same file whether the disk or the record
// writes it as one letter or as a letter and an accent (macOS, some shares).
func TestTidyKnowsAnAccentWrittenEitherWay(t *testing.T) {
	const one, two = "Am\u00e9lie (2001).mkv", "Ame\u0301lie (2001).mkv"
	for _, c := range [][2]string{{one, two}, {two, one}} {
		root := t.TempDir()
		for _, n := range []string{c[0], "Alien (1979).mkv", "Heat (1995).mkv"} {
			writeFile(t, filepath.Join(root, "Marvel", n), n)
		}
		kept := keepMovies(map[string]bool{"Marvel/" + c[1]: true}, false)
		p := planTidy(mediafiles.NamingSettings{}, root, kept, false)
		if len(p.Moves)+len(p.Blocked) != 2 || LooseMovieCount(root, []string{"Marvel"}, kept) != 2 {
			t.Fatalf("on disk %q: moves %+v blocked %+v", c[0], p.Moves, p.Blocked)
		}
	}
}

// A subtitle the Library has a record of stays, whatever it is named after.
func TestTidyLeavesKnownSubtitles(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	lf := addFolder(t, s)
	at := func(rel string) string { return filepath.Join(lf.Path, filepath.FromSlash(rel)) }
	for _, n := range []string{"Dune Part Two (2024).mkv", "Alien (1979).mkv", "Alien (1979).en.srt", "Alien (1979).sv.srt"} {
		writeFile(t, at("Marvel/"+n), n)
	}
	if _, err := AddMovie(ctx, s, dune, AddOptions{LibraryFolderID: lf.ID, Adopt: &Adoption{FolderName: "Marvel", SharedFolder: true, File: "Marvel/Dune Part Two (2024).mkv", Size: 1}}, nil, now, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, relative_path, origin, state)
			SELECT created_at, created_by, updated_at, updated_by, id, 'sv', 'beside', 'Marvel/Alien (1979).sv.srt', 'found', 'present' FROM files LIMIT 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p, err := PlanTidy(ctx, s.Read(), lf.ID)
	if err != nil || len(p.Moves) != 1 || len(p.Moves[0].Files) != 1 || p.Moves[0].Files[0].From != "Marvel/Alien (1979).en.srt" {
		t.Fatalf("plan %+v %v", p.Moves, err)
	}
}

// TEMP
func TestTempKeptSpeed(t *testing.T) {
	owned := map[string]bool{}
	for d := 0; d < 400; d++ {
		for f := 0; f < 50; f++ {
			owned["Group "+strconv.Itoa(d)+"/Some Movie "+strconv.Itoa(f)+" (1999).mkv"] = true
		}
	}
	start := time.Now()
	for d := 0; d < 400; d++ {
		tempKept(owned, "Group "+strconv.Itoa(d))
	}
	t.Logf("SPEED per-folder scan, 20000 files, 400 folders: %v", time.Since(start))
	start = time.Now()
	keepMovies(owned, false)
	t.Logf("SPEED one index: %v", time.Since(start))
}
func tempKept(owned map[string]bool, rel string) int {
	n := 0
	for p := range owned {
		if path.Dir(p) != rel || !videoExt[strings.ToLower(path.Ext(p))] {
			continue
		}
		base := strings.TrimSuffix(path.Base(p), path.Ext(p))
		if movieKey(base) != "" {
			n++
		}
	}
	return n
}
