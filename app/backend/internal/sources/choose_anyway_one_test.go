package sources

import (
	"cmp"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// onePick is a movie or one episode with a Library on disk and one Source that
// offers one release for it.
type onePick struct {
	fixture
	sr        *Searcher
	lib, stem string // stem is the title as releases write it
	release   string
}

const onePickQuality = ".1080p.WEBRip.x264-GROUP"

func onePickOf(t *testing.T, kind, quality string) onePick {
	t.Helper()
	p := onePick{}
	if kind == "movie" {
		p.stem = "Dune.Part.Two.2024"
		p.release = p.stem + quality
		p.fixture = seed(t, feedServer(t, tvRSS(p.release+"|9000")))
		p.sr = &Searcher{Store: p.s}
		setSetting(t, p.fixture, "import_size_floors", "false")
	} else {
		p.stem = "Copper.Valley.S01E01"
		p.release = p.stem + quality
		w := twelveEpisodes(t, p.release, "")
		p.fixture, p.sr = w.fixture, w.sr
		p.slotID = w.slots["S01E01"]
	}
	if err := p.s.Read().QueryRow("SELECT f.path FROM slots s JOIN versions v ON v.id = s.version_id JOIN library_folders f ON f.id = v.library_folder_id WHERE s.id = ?", p.slotID).Scan(&p.lib); err != nil {
		t.Fatal(err)
	}
	return p
}

// have puts a copy in the Library and on disk, in place of any other.
func (p onePick) have(t *testing.T, copyOf string) {
	t.Helper()
	name := p.stem + "." + copyOf
	if err := os.WriteFile(filepath.Join(p.lib, name+".mkv"), []byte("old copy!!"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.s.Write(t.Context(), func(tx *sql.Tx) error {
		var ver int64
		if err := tx.QueryRow("SELECT version_id FROM slots WHERE id = ?", p.slotID).Scan(&ver); err != nil {
			return err
		}
		f := &mediafiles.File{SlotIDs: []int64{p.slotID}, VersionID: ver, RelativePath: name + ".mkv", Size: 10, Languages: []string{}, MediaInfo: map[string]any{},
			ReleaseName: &name, Origin: "imported", PlacedBy: "move", State: "present", Role: "main"}
		if _, err := database.Insert(tx, "files", f, domain.System); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE slots SET file_id = ?, state = 'in_library' WHERE id = ?", f.ID, p.slotID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// list searches for a person's list and returns the release.
func (p onePick) list(t *testing.T) domain.Release {
	t.Helper()
	runKind(t, p.fixture, p.sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: p.slotID}, map[string]any{"choose": false, "by_hand": true})
	return relByName(t, p.fixture, p.release)
}

// fetch downloads the pick as one file and imports it.
func (p onePick) fetch(t *testing.T, rel domain.Release, file string) *mediafiles.Import {
	t.Helper()
	dl := t.TempDir()
	if err := os.WriteFile(filepath.Join(dl, file), []byte("new copy"), 0o644); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := p.s.Write(t.Context(), func(tx *sql.Tx) error {
		d := &domain.Downloader{Name: "r", Adapter: "rtorrent", Protocol: "torrent", URL: "http://r", Category: "holyarrs", PathMap: []domain.PathMap{}, AfterImport: "leave", State: "ok"}
		if _, err := database.Insert(tx, "downloaders", d, domain.System); err != nil {
			return err
		}
		x := &domain.Download{DownloaderID: d.ID, ReleaseID: &rel.ID, SlotIDs: []int64{p.slotID}, ExternalID: "abc", Progress: 1, State: "finished",
			FilesSeen: []domain.SeenFile{{Name: file, Size: 8}}, SavePath: dl, StartedBy: domain.System}
		var err error
		if id, err = database.Insert(tx, "downloads", x, domain.System); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE slots SET state = 'downloading', active_download_id = ? WHERE id = ?", id, p.slotID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	imp, err := (&importer.Importer{Store: p.s}).Import(t.Context(), id, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	return imp
}

// inLibrary is "old", "new" or "" for what the Library holds now.
func (p onePick) inLibrary(t *testing.T) string {
	t.Helper()
	var rel string
	err := p.s.Read().QueryRow("SELECT f.relative_path FROM slots s JOIN files f ON f.id = s.file_id WHERE s.id = ?", p.slotID).Scan(&rel)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	} else if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(p.lib, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	return string(b[:3])
}

// held counts the replaced copies kept in the Library's holding folder.
func (p onePick) held(t *testing.T) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(filepath.Join(p.lib, importer.HoldingDir), func(at string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(at); strings.HasPrefix(string(b), "old ") {
				n++
			}
		}
		return nil
	})
	return n
}

// A release picked anyway for one movie or one episode replaces the copy, also
// a better one, unless the copy is protected, came after the pick, or the file
// is worse than the release's name says.
func TestChooseAnyway_OneMovieOrEpisodeReachesTheLibrary(t *testing.T) {
	protectIt := func(t *testing.T, p onePick) {
		exec(t, p.fixture, "UPDATE files SET protected = 1 WHERE id = (SELECT file_id FROM slots WHERE id = ?)", p.slotID)
	}
	for _, c := range []struct {
		name    string
		quality string // of the release, onePickQuality when empty
		file    string // quality of the file inside, the release's when empty
		had     string // the copy when the list was made
		then    func(*testing.T, onePick)
		want    string
	}{
		{name: "a better copy", had: betterCopy, want: "new"},
		{name: "a copy as good", had: asGoodCopy, want: "new"},
		{name: "a quality the rules leave out", quality: ".DVDRip.x264-GROUP", had: betterCopy, want: "new"},
		{name: "a file that says no quality", file: ".x264-GROUP", had: betterCopy, want: "new"},
		{name: "a better file than the name says", file: ".1080p.BluRay.x264-GROUP", had: betterCopy, want: "new"},
		{name: "a file worse than the name says", file: ".1080p.HDTV.x264-GROUP", had: betterCopy, want: "old"},
		{name: "a smaller file than the name says", file: ".720p.WEBRip.x264-GROUP", had: betterCopy, want: "old"},
		{name: "protected after the pick", had: betterCopy, then: protectIt, want: "old"},
		{name: "a better copy came after the pick", quality: ".DVDRip.x264-GROUP", want: "old",
			then: func(t *testing.T, p onePick) { p.have(t, betterCopy) }},
	} {
		for _, kind := range []string{"movie", "episode"} {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				p := onePickOf(t, kind, cmp.Or(c.quality, onePickQuality))
				if c.had != "" {
					p.have(t, c.had)
				}
				rel := p.list(t)
				var nf *NeedsForceError
				if _, err := p.sr.Choose(t.Context(), rel.ID, p.slotID, false, domain.System); !errors.As(err, &nf) {
					t.Fatalf("a plain pick is not asked about: %v (%v)", err, rel.Verdict["reasons"])
				}
				if _, err := p.sr.Choose(t.Context(), rel.ID, p.slotID, true, domain.System); err != nil {
					t.Fatal(err)
				}
				if c.then != nil {
					c.then(t, p)
				}
				file := p.stem + cmp.Or(c.file, c.quality, onePickQuality) + ".mkv"
				imp := p.fetch(t, rel, file)
				if got := p.inLibrary(t); got != c.want {
					t.Errorf("the Library holds %q, want %q (%+v)", got, c.want, imp.Plan)
				}
				if got, want := p.held(t), map[string]int{"new": 1}[c.want]; got != want {
					t.Errorf("%d old copies in the holding folder, want %d", got, want)
				}
			})
		}
	}
}

// Only the release that was confirmed replaces a better copy: one HolyArrs
// picks itself, or another of the same name, does not.
func TestChooseAnyway_OneCopyStaysWithoutTheConfirmation(t *testing.T) {
	for _, kind := range []string{"movie", "episode"} {
		t.Run(kind+"/never picked by hand", func(t *testing.T) {
			p := onePickOf(t, kind, onePickQuality)
			p.have(t, betterCopy)
			if p.fetch(t, p.list(t), p.release+".mkv"); p.inLibrary(t) != "old" {
				t.Error("the better copy was replaced")
			}
		})
		t.Run(kind+"/another release of the same name", func(t *testing.T) {
			p := onePickOf(t, kind, onePickQuality)
			p.have(t, betterCopy)
			picked := p.list(t)
			if _, err := p.sr.Choose(t.Context(), picked.ID, p.slotID, true, domain.System); err != nil {
				t.Fatal(err)
			}
			exec(t, p.fixture, "UPDATE slots SET state = 'in_library' WHERE id = ?", p.slotID)
			other := p.list(t)
			if other.ID == picked.ID {
				t.Fatal("the second search stored no release of its own")
			}
			if p.fetch(t, other, p.release+".mkv"); p.inLibrary(t) != "old" {
				t.Error("the better copy was replaced")
			}
		})
	}
}
