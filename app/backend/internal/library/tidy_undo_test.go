package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// tidied is a Library folder whose loose files a tidy moved (Alien.mkv and
// names), with Heat adopted from its new folder.
func tidied(t *testing.T, names ...string) (*Service, *database.Store, mediafiles.LibraryFolder, int64) {
	t.Helper()
	s := open(t)
	lf := addFolder(t, s)
	// One movie alone in a folder is not loose, so there is always a second.
	names = append([]string{"Alien (1979).mkv"}, names...)
	for _, n := range names {
		writeFile(t, filepath.Join(lf.Path, n), n)
	}
	ctx := context.Background()
	p, err := PlanTidy(ctx, s.Read(), lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := ApplyTidy(ctx, s, lf.ID, p.Hash, domain.System); err != nil || res.Moved != len(names) {
		t.Fatalf("tidy %+v %v", res, err)
	}
	svc := &Service{Store: s, Metadata: adoptTMDB, Now: func() time.Time { return now }}
	got, err := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: "Heat (1995)", TMDB: "949"}}, domain.System)
	if err != nil || got[0].TitleID == 0 {
		t.Fatalf("adopt %+v %v", got, err)
	}
	return svc, s, lf, got[0].TitleID
}

func failedWhy(res TidyResult) map[string]string {
	out := map[string]string{}
	for _, f := range res.Failed {
		out[f.From] = f.Why
	}
	return out
}

// A movie adopted after the tidy stays where the Library knows it, with its
// subtitle, .nfo and picture; the others go back. Once the movie leaves the
// Library, Undo puts it back too.
func TestUndoTidyLeavesAdoptedFiles(t *testing.T) {
	svc, s, lf, title := tidied(t, "Alien (1979).nfo", "Heat (1995).mkv", "Heat (1995).en.srt", "Heat (1995).nfo", "Heat (1995)-poster.jpg")
	ctx := context.Background()
	res, err := UndoTidy(ctx, s, lf.ID, domain.System)
	if err != nil || res.Moved != 2 || len(res.Failed) != 4 {
		t.Fatalf("undo %+v %v", res, err)
	}
	why := failedWhy(res)
	if why["Heat (1995)/Heat (1995).mkv"] != tidyInLibrary || why["Heat (1995)/Heat (1995).nfo"] != tidyWithLibrary {
		t.Fatalf("reasons %v", why)
	}
	for _, n := range []string{"Heat (1995).mkv", "Heat (1995).en.srt", "Heat (1995).nfo", "Heat (1995)-poster.jpg"} {
		if !exists(filepath.Join(lf.Path, "Heat (1995)", n)) || exists(filepath.Join(lf.Path, n)) {
			t.Fatalf("%s left the adopted movie", n)
		}
	}
	if !exists(filepath.Join(lf.Path, "Alien (1979).mkv")) || !exists(filepath.Join(lf.Path, "Alien (1979).nfo")) {
		t.Fatal("a movie not in the Library did not go back")
	}

	if _, err := svc.Remove(ctx, title, RemoveChoice{}, true, domain.System); err != nil {
		t.Fatal(err)
	}
	res, err = UndoTidy(ctx, s, lf.ID, domain.System)
	if err != nil || res.Moved != 4 || len(res.Failed) != 0 || !exists(filepath.Join(lf.Path, "Heat (1995).mkv")) || exists(filepath.Join(lf.Path, "Heat (1995)")) {
		t.Fatalf("undo after the movie left %+v %v", res, err)
	}
}

// A file the Library marks missing may come back (a drive that was off), so
// its record keeps its place too.
func TestUndoTidyLeavesMissingFiles(t *testing.T) {
	_, s, lf, _ := tidied(t, "Heat (1995).mkv", "Heat (1995).nfo")
	tidyExec(t, s, "UPDATE files SET state = 'missing'")
	res, err := UndoTidy(context.Background(), s, lf.ID, domain.System)
	if err != nil || res.Moved != 1 || len(res.Failed) != 2 || !exists(filepath.Join(lf.Path, "Heat (1995)", "Heat (1995).mkv")) {
		t.Fatalf("undo %+v %v", res, err)
	}
}

// A subtitle HolyArrs keeps a record of stays even with no other sign.
func TestUndoTidyLeavesKnownSubtitles(t *testing.T) {
	_, s, lf, _ := tidied(t, "Heat (1995).mkv", "Heat (1995).en.srt")
	tidyExec(t, s, "DELETE FROM files WHERE relative_path LIKE '%.srt'")
	tidyExec(t, s, "DELETE FROM subtitles")
	tidyExec(t, s, `INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, relative_path, origin, state)
		SELECT created_at, created_by, updated_at, updated_by, id, 'en', 'beside', 'Heat (1995)/Heat (1995).en.srt', 'found', 'present' FROM files LIMIT 1`)
	res, err := UndoTidy(context.Background(), s, lf.ID, domain.System)
	if err != nil || failedWhy(res)["Heat (1995)/Heat (1995).en.srt"] != tidyInLibrary {
		t.Fatalf("undo %+v %v", res, err)
	}
}

// Another cut in the same folder that the Library does not know goes back
// with its own files; the adopted one keeps its own.
func TestUndoTidyPutsAnUnknownCutBack(t *testing.T) {
	_, s, lf, _ := tidied(t, "Heat (1995).mkv", "Heat (1995).nfo", "Heat (1995)-Cut.mkv", "Heat (1995)-Cut.nfo")
	tidyExec(t, s, "DELETE FROM files WHERE relative_path != 'Heat (1995)/Heat (1995).mkv'")
	res, err := UndoTidy(context.Background(), s, lf.ID, domain.System)
	if err != nil || res.Moved != 3 || len(res.Failed) != 2 {
		t.Fatalf("undo %+v %v", res, err)
	}
	for _, n := range []string{"Heat (1995)-Cut.mkv", "Heat (1995)-Cut.nfo", "Heat (1995)/Heat (1995).mkv", "Heat (1995)/Heat (1995).nfo"} {
		if !exists(filepath.Join(lf.Path, filepath.FromSlash(n))) {
			t.Fatalf("%s is not there", n)
		}
	}
}

// An upgrade or a rename gave the adopted video a new name while its side files
// kept theirs: they stay in the folder with it. The old video name is listed
// once, with a reason, and then forgotten.
func TestUndoTidyKeepsSideFilesWithARenamedVideo(t *testing.T) {
	sides := []string{"Heat (1995).en.srt", "Heat (1995).nfo", "Heat (1995)-poster.jpg"}
	_, s, lf, _ := tidied(t, append([]string{"Heat (1995).mkv"}, sides...)...)
	ctx := context.Background()
	dir := filepath.Join(lf.Path, "Heat (1995)")
	if err := os.Rename(filepath.Join(dir, "Heat (1995).mkv"), filepath.Join(dir, "Heat (1995) 2160p.mkv")); err != nil {
		t.Fatal(err)
	}
	// Only the video's own record is left, so nothing else holds the side files.
	tidyExec(t, s, "DELETE FROM files WHERE relative_path != 'Heat (1995)/Heat (1995).mkv'")
	tidyExec(t, s, "UPDATE files SET relative_path = 'Heat (1995)/Heat (1995) 2160p.mkv'")
	res, err := UndoTidy(ctx, s, lf.ID, domain.System)
	why := failedWhy(res)
	if err != nil || res.Moved != 1 || len(why) != 4 || why["Heat (1995)/Heat (1995).mkv"] != tidyGone {
		t.Fatalf("undo %+v %v", res, err)
	}
	for _, n := range sides {
		if why["Heat (1995)/"+n] != tidyWithLibrary || !exists(filepath.Join(dir, n)) || exists(filepath.Join(lf.Path, n)) {
			t.Fatalf("%s left the renamed movie: %v", n, why)
		}
	}
	if res, err = UndoTidy(ctx, s, lf.ID, domain.System); err != nil || len(res.Failed) != 3 {
		t.Fatalf("second undo %+v %v", res, err)
	}
}

// A moved folder that is not there may be on a drive that is off, so its
// files stay in the undo and go back once it returns.
func TestUndoTidyKeepsFilesOfAnAbsentFolder(t *testing.T) {
	s := open(t)
	lf := addFolder(t, s)
	writeFile(t, filepath.Join(lf.Path, "Alien (1979).mkv"), "a")
	writeFile(t, filepath.Join(lf.Path, "Heat (1995).mkv"), "h")
	ctx := context.Background()
	p, _ := PlanTidy(ctx, s.Read(), lf.ID)
	if res, err := ApplyTidy(ctx, s, lf.ID, p.Hash, domain.System); err != nil || res.Moved != 2 {
		t.Fatalf("tidy %+v %v", res, err)
	}
	dir, away := filepath.Join(lf.Path, "Heat (1995)"), filepath.Join(t.TempDir(), "away")
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	res, err := UndoTidy(ctx, s, lf.ID, domain.System)
	if err != nil || res.Moved != 1 || failedWhy(res)["Heat (1995)/Heat (1995).mkv"] != tidyNoFolder {
		t.Fatalf("undo %+v %v", res, err)
	}
	if err := os.Rename(away, dir); err != nil {
		t.Fatal(err)
	}
	if res, err = UndoTidy(ctx, s, lf.ID, domain.System); err != nil || res.Moved != 1 || !exists(filepath.Join(lf.Path, "Heat (1995).mkv")) {
		t.Fatalf("undo once it is back %+v %v", res, err)
	}
}

// Tidy and Undo wait for the file lock, and move nothing when they give up.
func TestTidyWaitsForTheFileLock(t *testing.T) {
	s := open(t)
	lf := addFolder(t, s)
	loose := filepath.Join(lf.Path, "Heat (1995).mkv")
	writeFile(t, loose, "h")
	writeFile(t, filepath.Join(lf.Path, "Alien (1979).mkv"), "a")
	ctx := context.Background()
	p, _ := PlanTidy(ctx, s.Read(), lf.ID)
	blocked := func(run func(context.Context) error) {
		t.Helper()
		unlock := s.LockFiles()
		defer unlock()
		short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		if err := run(short); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("did not wait for the file lock: %v", err)
		}
	}
	tidy := func(ctx context.Context) error { _, err := ApplyTidy(ctx, s, lf.ID, p.Hash, domain.System); return err }
	undo := func(ctx context.Context) error { _, err := UndoTidy(ctx, s, lf.ID, domain.System); return err }
	blocked(tidy)
	if !exists(loose) {
		t.Fatal("tidy moved a file without the lock")
	}
	if err := tidy(ctx); err != nil {
		t.Fatal(err)
	}
	blocked(undo)
	if exists(loose) {
		t.Fatal("undo moved a file without the lock")
	}
	if err := undo(ctx); err != nil || !exists(loose) {
		t.Fatalf("undo %v", err)
	}
}

func tidyExec(t *testing.T, s *database.Store, q string) {
	t.Helper()
	if err := s.Write(context.Background(), func(tx *sql.Tx) error { _, err := tx.Exec(q); return err }); err != nil {
		t.Fatal(err)
	}
}
