package downloads

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func writeJobFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A finished job outside the save folder and every path pair lists no file,
// whatever its name looks like, and keeps the folder it is in.
func TestFinishedOutsideTheRootsListsNoFile(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "downloads")
	done := filepath.Join(base, "downloads2") // the root's name is its prefix
	writeJobFile(t, filepath.Join(root, "in", "a.mkv"))
	writeJobFile(t, filepath.Join(done, "Artist-Album.FLAC", "01.flac"))
	writeJobFile(t, filepath.Join(done, "Plain", "a.mkv"))
	writeJobFile(t, filepath.Join(done, "Loose.mkv"))
	link := filepath.Join(done, "link")
	if err := os.Symlink(filepath.Join(root, "in"), link); err != nil {
		t.Logf("no symlinks here: %v", err)
		link = filepath.Join(done, "Plain")
	}
	elsewhere := []domain.PathMap{{Theirs: "/elsewhere", Ours: filepath.Join(base, "pair") + string(filepath.Separator)}}
	for _, content := range []string{
		filepath.Join(done, "Artist-Album.FLAC"), filepath.Join(done, "Plain"), filepath.Join(done, "Loose.mkv"),
		filepath.Join(done, "Gone.FLAC"), link,
	} {
		save, files := readFinished(Job{ContentPath: content, SavePath: content, Size: 2048}, elsewhere, root)
		if len(files) != 0 || save != done {
			t.Errorf("%s: save %q files %+v", content, save, files)
		}
	}
	// A path pair with a trailing slash reads the folder.
	pair := []domain.PathMap{{Theirs: done + "/", Ours: done + "/"}}
	for content, want := range map[string]string{"Artist-Album.FLAC": "Artist-Album.FLAC/01.flac", "Loose.mkv": "Loose.mkv"} {
		save, files := readFinished(Job{ContentPath: filepath.Join(done, content)}, pair, root)
		if len(files) != 1 || files[0].Name != want || save != done {
			t.Errorf("%s with a pair: save %q files %+v", content, save, files)
		}
	}
	// An empty folder that is itself the only root was read: it is kept as the
	// folder, not its parent.
	empty := filepath.Join(done, "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if save, files := readFinished(Job{ContentPath: empty}, nil, empty); len(files) != 0 || save != empty {
		t.Errorf("empty root: save %q files %+v", save, files)
	}
}

type unreadKind struct {
	name, folder, file string
	make               func(t *testing.T, w *world)
}

// unreadKinds turns the movie world into a show's episode or an artist's track.
var unreadKinds = []unreadKind{
	{"movie", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS", "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS.mkv", func(*testing.T, *world) {}},
	{"show", "Copper.Valley.S01E01.1080p.WEB.H264-HOLYARRS", "Copper.Valley.S01E01.1080p.WEB.H264-HOLYARRS.mkv", func(t *testing.T, w *world) {
		w.exec(t, "UPDATE titles SET kind = 'show', name = 'Copper Valley', sort_name = 'copper valley', year = 2025, episode_order = 'aired'")
		w.exec(t, "UPDATE library_folders SET kind = 'show'")
		w.exec(t, `UPDATE items SET kind = 'episode', numbers = '{"season":1,"episode":1}', name = 'The Mill'`)
		w.exec(t, "UPDATE releases SET name = 'Copper.Valley.S01E01.1080p.WEB.H264-HOLYARRS'")
	}},
	{"music", "Lab.Band-First.Light.2020.FLAC", "01 - Dawn.flac", func(t *testing.T, w *world) {
		w.exec(t, "UPDATE titles SET kind = 'artist', name = 'Lab Band', sort_name = 'lab band', year = NULL")
		w.exec(t, "UPDATE library_folders SET kind = 'music'")
		w.exec(t, "UPDATE versions SET pick_rules_id = (SELECT id FROM pick_rules WHERE name = 'Lossless first')")
		w.exec(t, "UPDATE releases SET name = 'Lab Band - First Light (2020) [FLAC]'")
		if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
			var title int64
			if err := tx.QueryRow("SELECT id FROM titles").Scan(&title); err != nil {
				return err
			}
			p := &mediafiles.Part{TitleID: title, Kind: "album", Name: "First Light", SourceIDs: map[string]string{},
				Pressings: []mediafiles.Pressing{}, SecondaryTypes: []string{}, Included: true}
			if _, err := database.Insert(tx, "parts", p, domain.System); err != nil {
				return err
			}
			_, err := tx.Exec(`UPDATE items SET kind = 'track', part_id = ?, numbers = '{"disc":1,"track":1}', name = 'Dawn'`, p.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}},
}

// unreadJob is a finished Usenet job of kind k saved at job, read as the poll
// reads it and imported for real.
func unreadJob(t *testing.T, k unreadKind, root, job string) (*world, *Manager, int64) {
	t.Helper()
	w, m := setup(t)
	id := grabbed(t, w, m)
	k.make(t, w)
	w.exec(t, "UPDATE library_folders SET path = ?", t.TempDir())
	w.exec(t, "UPDATE downloaders SET protocol = 'usenet', adapter = 'sabnzbd'")
	w.exec(t, `INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES ('what_to_pick', 'import_size_floors', 'false', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')
		ON CONFLICT (grp, key) DO UPDATE SET value = excluded.value`)
	j := Job{ID: hash, State: StateFinished, SavePath: filepath.Dir(job), ContentPath: job, Size: 2048}
	useEngine(m, &jobEngine{job: j})
	m.SavePath = root
	save, files := readFinished(j, nil, root)
	if len(files) != 0 {
		w.exec(t, "UPDATE downloads SET files_seen = ?", `[{"name":"`+files[0].Name+`","size":2048,"progress":1}]`)
	} else {
		w.exec(t, "UPDATE downloads SET files_seen = '[]'")
	}
	w.exec(t, "UPDATE downloads SET state = 'finished', progress = 1, save_path = ?, finished_at = '2026-01-01T00:00:00Z' WHERE id = ?", save, id)
	w.exec(t, "UPDATE slots SET state = 'downloading', active_download_id = ? WHERE id = ?", id, w.slotID)
	im := &importer.Importer{Store: w.s, SavePath: root}
	m.OnFinished = func(ctx context.Context, id int64) {
		if _, err := im.Import(ctx, id, false, domain.System); err != nil {
			t.Errorf("import: %v", err)
		}
	}
	m.OnFinished(context.Background(), id)
	return w, m, id
}

func wantReason(t *testing.T, w *world, part string) string {
	t.Helper()
	sl := w.slot(t)
	if sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || !strings.Contains(*sl.LastReason, part) {
		why := ""
		if sl.LastReason != nil {
			why = *sl.LastReason
		}
		t.Fatalf("slot %s reason %q, want %q", sl.State, why, part)
	}
	return *sl.LastReason
}

func addPair(t *testing.T, w *world, dir string) {
	t.Helper()
	q := strings.ReplaceAll(dir, `\`, `\\`)
	w.exec(t, "UPDATE downloaders SET path_map = ?", `[{"theirs":"`+q+`","ours":"`+q+`"}]`)
}

// Movies, shows and music: a job in a readable folder HolyArrs does not read
// says so and names the folder; after the path pair Import again imports the
// same download.
func TestImportOfAFolderNotRead(t *testing.T) {
	for _, k := range unreadKinds {
		t.Run(k.name, func(t *testing.T) {
			root, done := t.TempDir(), t.TempDir()
			job := filepath.Join(done, k.folder)
			writeJobFile(t, filepath.Join(job, k.file))
			w, m, id := unreadJob(t, k, root, job)
			want := "HolyArrs doesn't read the folder this download is saved in: " + done +
				"; add a path pair for it in Settings › Downloaders, or press Test there, then import again"
			if got := wantReason(t, w, want); got != want || !importer.CanImportAgain(got) {
				t.Fatalf("reason %q", got)
			}
			// Nothing fixed: the same line, no second download.
			if err := m.ImportAgain(context.Background(), id, luis); err != nil {
				t.Fatal(err)
			}
			wantReason(t, w, want)
			addPair(t, w, done)
			if err := m.ImportAgain(context.Background(), id, luis); err != nil {
				t.Fatal(err)
			}
			if sl := w.slot(t); sl.State != mediafiles.SlotInLibrary {
				t.Fatalf("slot %s reason %v", sl.State, sl.LastReason)
			}
			if d := w.download(t, id); len(d.FilesSeen) != 1 || d.SavePath != done || w.countDownloads(t) != 1 {
				t.Fatalf("files %v in %q", d.FilesSeen, d.SavePath)
			}
		})
	}
}

// A folder inside the save folder that was read and holds no matching file
// still says that no file matched.
func TestImportOfAReadFolderKeepsNoMatch(t *testing.T) {
	for _, k := range unreadKinds {
		t.Run(k.name, func(t *testing.T) {
			root := t.TempDir()
			job := filepath.Join(root, k.folder)
			writeJobFile(t, filepath.Join(job, "notes.txt"))
			w, _, _ := unreadJob(t, k, root, job)
			wantReason(t, w, "no file in the download matched")
		})
	}
}

// A download already stored with its folder as one file (a name ending like an
// extension) is read again by Import again.
func TestImportAgainDropsAFolderListedAsAFile(t *testing.T) {
	root, done := t.TempDir(), t.TempDir()
	k := unreadKinds[2]
	job := filepath.Join(done, k.folder)
	writeJobFile(t, filepath.Join(job, k.file))
	w, m, id := unreadJob(t, k, root, job)
	stale := func() {
		w.exec(t, "UPDATE downloads SET files_seen = ?", `[{"name":"`+k.folder+`","size":2048,"progress":1}]`)
		w.exec(t, "UPDATE slots SET state = 'needs_a_decision', last_reason = 'no file in the download matched a track; match the files by hand'")
	}
	stale()
	if err := m.ImportAgain(context.Background(), id, luis); err != nil {
		t.Fatal(err)
	}
	wantReason(t, w, "doesn't read the folder")
	if d := w.download(t, id); len(d.FilesSeen) != 0 {
		t.Fatalf("files %v", d.FilesSeen)
	}
	stale()
	addPair(t, w, done)
	if err := m.ImportAgain(context.Background(), id, luis); err != nil {
		t.Fatal(err)
	}
	if sl := w.slot(t); sl.State != mediafiles.SlotInLibrary {
		t.Fatalf("slot %s reason %v", sl.State, sl.LastReason)
	}
}
