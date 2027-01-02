package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	drownDir = "Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory"
	missing  = "SELECT count(*) FROM files WHERE state = 'missing'"
	fileRows = "SELECT count(*) FROM files WHERE state IN ('present', 'missing')"
)

// stocked is a Library with an ebook and an audiobook in one folder and an
// audiobook of 80 parts in another.
func stocked(t *testing.T) *bookRig {
	t.Helper()
	r := books(t)
	b := saltLantern()
	b.Editions[2].LengthMS = 10_000
	r.shelf["bk-lantern"], r.shelf["bk-observatory"] = b, observatory()
	r.put("both-forms", "eighty-parts")
	for _, got := range r.adopt(AdoptChoice{Folder: saltDir, ID: "holyarrs:bk-lantern"}, AdoptChoice{Folder: drownDir, ID: "holyarrs:bk-observatory"}) {
		if got.Error != "" {
			t.Fatalf("%+v", got)
		}
	}
	return r
}

func (r *bookRig) rescan(want RescanResult) {
	r.t.Helper()
	got, err := r.Rescan(r.ctx, domain.System)
	if err != nil {
		r.t.Fatal(err)
	}
	if want.Folders = 1; got != want {
		r.t.Errorf("rescan: %+v, want %+v", got, want)
	}
}

func (r *bookRig) rename(from, to string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(r.root, to)), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(r.root, from), filepath.Join(r.root, to)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *bookRig) remove(rel string) {
	r.t.Helper()
	if err := os.RemoveAll(filepath.Join(r.root, rel)); err != nil {
		r.t.Fatal(err)
	}
}

// A renamed part keeps its place, a part that is gone is missing, an added ebook
// joins its book and a moved folder is found again. Nothing is doubled.
func TestRescanBooks(t *testing.T) {
	r := stocked(t)
	r.rescan(RescanResult{})
	events := func(want int) {
		t.Helper()
		var n int
		if err := r.Store.ReadEvents().QueryRow("SELECT count(*) FROM events WHERE kind IN ('file_missing', 'file_back', 'renamed')").Scan(&n); err != nil || n != want {
			t.Errorf("%d events, want %d, %v", n, want, err)
		}
	}
	events(0)

	r.rename(drownDir+"/The Drowned Observatory - 7.mp3", drownDir+"/The Drowned Observatory - seventh.mp3")
	r.rename(saltDir, "Read/The Salt Lantern")
	r.remove(drownDir + "/The Drowned Observatory - 80.mp3")
	if err := bookfiles.Write(r.root, []bookfiles.File{{Path: drownDir + "/The Drowned Observatory.epub", Data: bookfiles.Make("epub", bookfiles.DrownedObservatoryAudio)}}); err != nil {
		t.Fatal(err)
	}
	at := r.clock.Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(r.root, drownDir, "The Drowned Observatory.epub"), at, at); err != nil {
		t.Fatal(err)
	}
	r.rescan(RescanResult{Missing: 1, Found: 1})
	r.want("the books", "The Drowned Observatory audiobook holyarrs:ed-o in "+drownDir+" 1 in_library: "+drownDir+"/The Drowned Observatory - 1.mp3 +79"+
		" | The Drowned Observatory ebook any in "+drownDir+" 1 in_library: "+drownDir+"/The Drowned Observatory.epub +0"+
		" | The Salt Lantern ebook holyarrs:ed-e in Read/The Salt Lantern 1 in_library: Read/The Salt Lantern/The Salt Lantern.epub +1"+
		" | The Salt Lantern audiobook holyarrs:ed-a in Read/The Salt Lantern 1 in_library: Read/The Salt Lantern/The Salt Lantern.m4b +0", shelfOf)
	r.want("part 7", "7", "SELECT json_extract(media_info, '$.part') FROM files WHERE relative_path LIKE '%seventh.mp3'")
	r.want("part 80", "80 missing", "SELECT json_extract(media_info, '$.part') || ' ' || state FROM files WHERE state = 'missing'")
	events(4) // one part renamed, one missing, both forms of the other book moved
	r.rescan(RescanResult{})
}

// A new part, a changed one and a whole new copy are taken in, and what is
// still being copied waits.
func TestRescanBooksNewFiles(t *testing.T) {
	r := stocked(t)
	seven := filepath.Join(r.root, drownDir, "The Drowned Observatory - 7.mp3")
	raw, err := os.ReadFile(seven)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seven, append(raw, raw...), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh := r.clock.Add(-30 * time.Second)
	if err := os.Chtimes(seven, fresh, fresh); err != nil {
		t.Fatal(err)
	}
	was := r.list("SELECT media_info FROM files WHERE relative_path LIKE '%- 7.mp3'")
	r.rescan(RescanResult{})
	if r.list("SELECT media_info FROM files WHERE relative_path LIKE '%- 7.mp3'") != was {
		t.Error("a file that is still being written was read")
	}
	r.clock = r.clock.Add(time.Hour)
	r.rescan(RescanResult{})
	r.want("the changed part", "7 1", "SELECT json_extract(media_info, '$.part') || ' ' || (json_extract(media_info, '$.inspection_size') = size AND size = ?) FROM files WHERE relative_path LIKE '%- 7.mp3'", 2*len(raw))
	r.want("files", "84", fileRows)

	// One file in place of the 80, called by the place the book is known to have.
	for _, f := range bookfiles.Set("eighty-parts") {
		if strings.HasSuffix(f.Path, ".mp3") {
			r.remove(f.Path)
		}
	}
	whole := bookfiles.DrownedObservatoryAudio
	whole.Seconds = 401
	if err := bookfiles.Write(r.root, []bookfiles.File{{Path: drownDir + "/The Drowned Observatory, Vol. 2.m4b", Data: bookfiles.Make("m4b", whole)}}); err != nil {
		t.Fatal(err)
	}
	r.settle(r.clock.Add(-time.Hour))
	r.rescan(RescanResult{Missing: 80, Found: 1})
	r.want("the new copy", drownDir+"/The Drowned Observatory, Vol. 2.m4b of 1", firstFile, r.list("SELECT id FROM versions WHERE folder_name = ?", drownDir))
	r.want("the old parts are gone", "0", missing)
}

// Another reader's recording in place of the files of one edition is left for a
// person. The same reading takes the place, also as a reissue with another id.
func TestRescanBooksReplaced(t *testing.T) {
	const copies = `SELECT coalesce(e.source_id, 'any') || ' has ' || replace(f.relative_path, v.folder_name || '/', '') || ' ' || f.state FROM versions v
		JOIN files f ON f.version_id = v.id LEFT JOIN book_editions e ON e.id = v.book_edition_id ORDER BY v.id, f.relative_path`
	gone := "holyarrs:ed-a has 01.mp3 missing | holyarrs:ed-a has 02.mp3 missing"
	for _, c := range []struct {
		name, reader, asin string
		found              int
		want, scan         string
	}{
		{"another reader", "Lucia Marsh", "B0FAKE0003", 0, gone, "matched"},
		{"a reader nobody knows", "Oren Pike", "", 0, gone, "unsure"},
		{"no reader named", "", "", 0, gone, "unsure"},
		{"the same reader", "Imogen Vale", "", 1, "holyarrs:ed-a has new.m4b present", "in_library"},
		{"a reissue", "Imogen Vale", "B0FAKE0009", 1, "holyarrs:ed-a has new.m4b present", "in_library"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := books(t)
			b := saltLantern()
			again := b.Editions[2]
			again.ID, again.ASINs = "ed-again", []string{"B0FAKE0009"}
			b.Editions = append(b.Editions, again)
			r.shelf["bk-lantern"] = b
			r.write("01.mp3", 1, 5)
			r.write("02.mp3", 2, 6)
			if got := r.adopt(AdoptChoice{Folder: saltDir, ID: "holyarrs:bk-lantern"}); got[0].Error != "" {
				t.Fatalf("%+v", got)
			}
			r.remove(saltDir + "/01.mp3")
			r.remove(saltDir + "/02.mp3")
			f := bookfiles.SaltLanternAudio
			f.Album, f.Title, f.Track, f.Seconds, f.Narrators, f.ASIN = f.Title, "", 0, 33, nil, c.asin
			if c.reader != "" {
				f.Narrators = []string{c.reader}
			}
			if err := bookfiles.Write(r.root, []bookfiles.File{{Path: saltDir + "/new.m4b", Data: bookfiles.Make("m4b", f)}}); err != nil {
				t.Fatal(err)
			}
			r.touch(saltDir+"/new.m4b", time.Hour)
			r.rescan(RescanResult{Missing: 2, Found: c.found})
			r.want("the copy", c.want, copies)
			if got := r.scan().Folders; len(got) != 1 || got[0].Status != c.scan {
				t.Errorf("the import page: %+v, want %s", got, c.scan)
			}
		})
	}
}

// A disk that is not there loses no book, for the whole Library and for one
// title. A book that is really gone is marked, and is back with its files.
func TestRescanBooksDiskAway(t *testing.T) {
	r := stocked(t)
	away := filepath.Join(t.TempDir(), "away")
	if err := os.Rename(filepath.Join(r.root, "Mara Ellwood"), away); err != nil {
		t.Fatal(err)
	}
	r.rescan(RescanResult{Unreachable: 1})
	if err := os.WriteFile(filepath.Join(r.root, "something else.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.rescan(RescanResult{Unreachable: 1})
	var id int64
	if err := r.Store.Read().QueryRow("SELECT id FROM titles WHERE name = 'The Salt Lantern'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if got, err := r.RescanTitle(r.ctx, id, domain.System); err != nil || got.Unreachable != 1 {
		t.Errorf("one title: %+v, %v", got, err)
	}
	r.want("nothing is missing", "0", missing)
	var seen, books int
	if err := r.Store.ReadEvents().QueryRow("SELECT count(*), count(CASE WHEN json_extract(data, '$.kind') = 'book' THEN 1 END) FROM events WHERE kind = ?", domain.EventFolderUnreachable).Scan(&seen, &books); err != nil || seen == 0 || books != seen {
		t.Errorf("%d of %d Events say they are of a books folder, %v", books, seen, err)
	}

	if err := os.Rename(away, filepath.Join(r.root, "Mara Ellwood")); err != nil {
		t.Fatal(err)
	}
	r.rename(drownDir, "../"+filepath.Base(r.root)+"/.kept")
	r.rescan(RescanResult{Missing: 80})
	r.want("the audiobook is missing whole, with its cue sheet", "81", missing)
	r.rename(".kept", drownDir)
	r.rescan(RescanResult{Back: 80})
	r.want("the first part leads again", drownDir+"/The Drowned Observatory - 1.mp3 of 80", firstFile, r.list("SELECT id FROM versions WHERE folder_name = ?", drownDir))
}

// Deleting one form from a folder both share takes only its own files, and what
// a person stopped is not brought back by a rescan.
func TestDeleteOneFormOfTwo(t *testing.T) {
	r := stocked(t)
	var id, ebook int64
	if err := r.Store.Read().QueryRow("SELECT title_id, id FROM versions WHERE folder_name = ? AND book_format = 'ebook'", saltDir).Scan(&id, &ebook); err != nil {
		t.Fatal(err)
	}
	plan, err := r.StopVersion(r.ctx, id, ebook, RemoveChoice{DeleteFiles: true}, true, domain.System)
	if err != nil || len(plan.Held) != 2 {
		t.Fatalf("%+v, %v", plan.Held, err)
	}
	if _, err := os.Stat(filepath.Join(r.root, saltDir, "The Salt Lantern.m4b")); err != nil {
		t.Error("the audiobook went too")
	}
	r.put("both-forms") // the same ebook appears again
	r.rescan(RescanResult{})
	r.want("the ebook stays out", "0", "SELECT count(*) FROM files WHERE version_id = ? AND state IN ('present', 'missing')", ebook)
}

// With books off a rescan leaves their folder alone.
func TestRescanLeavesBooksWhenOff(t *testing.T) {
	r := stocked(t)
	r.remove(drownDir)
	t.Setenv("HOLYARRS_FLAGS", "")
	if got, err := r.Rescan(r.ctx, domain.System); err != nil || got != (RescanResult{}) {
		t.Errorf("%+v, %v", got, err)
	}
	r.want("nothing is missing", "0", missing)
}

// Checking a book's file by hand reads it as a book.
func TestCheckBookFile(t *testing.T) {
	r := stocked(t)
	var f mediafiles.File
	if err := r.Store.Read().QueryRow("SELECT id FROM files WHERE relative_path LIKE '%.m4b'").Scan(&f.ID); err != nil {
		t.Fatal(err)
	}
	got, err := r.CheckFiles(r.ctx, []int64{f.ID}, domain.System)
	if err != nil || len(got) != 1 || got[0].Result != "read" || !strings.Contains(strings.Join(got[0].Facts, " "), "m4b") {
		t.Errorf("%+v, %v", got, err)
	}
}
