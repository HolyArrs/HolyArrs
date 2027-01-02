package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// observatory has an audiobook as long as 80 parts of five seconds.
func observatory() metadata.Book {
	return metadata.Book{ID: "bk-observatory", Title: "The Drowned Observatory", Language: "en", FirstPublished: "2018-10-02", Authors: []metadata.BookAuthorName{{ID: "au-1", Name: "Mara Ellwood"}},
		Series: []metadata.BookPlace{{ID: "se-1", Name: "The Tidewater Lamps", Position: "2", Main: true}}, EditionsComplete: true,
		Editions: []metadata.BookEdition{{ID: "ed-o", Format: "audiobook", Title: "The Drowned Observatory", Language: "en", Published: "2018-10-02", ASINs: []string{"B0FAKE0013"}, Narrators: []string{"Imogen Vale"}, LengthMS: 401_000}}}
}

// saltLantern is lantern as the made-up files name it: the first of its series.
func saltLantern() metadata.Book {
	b := lantern()
	b.Series[0].Position = "1"
	return b
}

// put writes sets of made-up files into the books folder, as if they had been
// there for a day.
func (r *bookRig) put(sets ...string) {
	r.t.Helper()
	for _, s := range sets {
		if err := bookfiles.Write(r.root, bookfiles.Set(s)); err != nil {
			r.t.Fatal(err)
		}
	}
	r.settle(r.clock.Add(-24 * time.Hour))
}

func (r *bookRig) settle(at time.Time) {
	r.t.Helper()
	if err := filepath.WalkDir(r.root, func(p string, _ fs.DirEntry, err error) error {
		if err == nil {
			err = os.Chtimes(p, at, at)
		}
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
}

// disk is every file with its time and contents.
func (r *bookRig) disk() string {
	r.t.Helper()
	var out strings.Builder
	if err := filepath.WalkDir(r.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		fi, err := d.Info()
		sum := sha256.Sum256(raw)
		fmt.Fprintln(&out, p, fi.ModTime().UnixNano(), hex.EncodeToString(sum[:]))
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
	return out.String()
}

func (r *bookRig) scan() AdoptPlan {
	r.t.Helper()
	var lf mediafiles.LibraryFolder
	if err := database.Get(r.ctx, r.Store.Read(), "library_folders", r.folderID(), &lf); err != nil {
		r.t.Fatal(err)
	}
	p, err := r.planBookAdopt(r.ctx, lf, "", nil, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return p
}

// rows is a plan in short: what each row is, of which book, with which forms.
func planLines(p AdoptPlan) string {
	var out []string
	for _, c := range p.Folders {
		s := c.Folder + ": " + c.Status
		if c.Match != nil {
			s += " " + c.Match.Name
		}
		if c.Book != nil {
			for _, f := range c.Book.Forms {
				s += fmt.Sprintf(", %d %s", f.Files, strings.Join(f.Types, "+"))
				if f.Edition != "" {
					s += " " + f.Edition
				}
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func (r *bookRig) wantPlan(what, want string) AdoptPlan {
	r.t.Helper()
	p := r.scan()
	if got := planLines(p); got != want {
		r.t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
	}
	return p
}

func (r *bookRig) adopt(choices ...AdoptChoice) []AdoptResult {
	r.t.Helper()
	out, err := r.Adopt(r.ctx, r.folderID(), choices, domain.System)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

const shelfOf = `SELECT t.name || ' ' || v.book_format || ' ' || coalesce(e.source_id, 'any') || ' in ' || v.folder_name || ' ' || v.shared_folder || ' ' || s.state || ': ' || coalesce(f.relative_path, 'nothing') || ' +' ||
	(SELECT count(*) FROM files c WHERE c.parent_file_id = f.id AND c.role = 'main') FROM versions v JOIN titles t ON t.id = v.title_id JOIN slots s ON s.version_id = v.id
	LEFT JOIN files f ON f.id = s.file_id LEFT JOIN book_editions e ON e.id = v.book_edition_id ORDER BY t.name, v.id`

// Both layouts come in as one book each: an ebook in two types with one main
// file beside its audiobook, and 80 parts in their order. Nothing on disk
// changes, and a second scan and import add nothing.
func TestAdoptBooks(t *testing.T) {
	r := books(t)
	b := saltLantern()
	b.Editions[2].LengthMS, b.Editions[3].LengthMS = 10_000, 9_000_000
	r.shelf["bk-lantern"], r.shelf["bk-observatory"] = b, observatory()
	r.put("both-forms", "eighty-parts")
	before := r.disk()
	const dir, deep = "Mara Ellwood/The Salt Lantern", "Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory"
	p := r.wantPlan("the scan", dir+": matched The Salt Lantern, 2 epub+mobi ed-e, 1 m4b ed-a\n"+deep+": matched The Drowned Observatory, 80 mp3 ed-o")
	if t.Failed() {
		for _, c := range p.Folders {
			t.Logf("%s: %s %+v", c.Folder, c.Why, c.Book)
		}
		return
	}
	for range 2 {
		for _, got := range r.adopt(AdoptChoice{Folder: dir, ID: p.Folders[0].Match.ID}, AdoptChoice{Folder: deep, ID: p.Folders[1].Match.ID}) {
			if got.TitleID == 0 || got.Error != "" {
				t.Fatalf("%+v", got)
			}
		}
		r.want("the books", "The Drowned Observatory audiobook holyarrs:ed-o in "+deep+" 0 in_library: "+deep+"/The Drowned Observatory - 1.mp3 +79"+
			" | The Salt Lantern ebook holyarrs:ed-e in "+dir+" 1 in_library: "+dir+"/The Salt Lantern.epub +1"+
			" | The Salt Lantern audiobook holyarrs:ed-a in "+dir+" 1 in_library: "+dir+"/The Salt Lantern.m4b +0", shelfOf)
		r.want("the parts in order", "80", `SELECT count(*) FROM files WHERE relative_path LIKE '%Observatory - ' || json_extract(media_info, '$.part') || '.mp3'`)
		r.want("files with the cue sheet", "84", "SELECT count(*) FROM files")
		r.want("titles", "2", "SELECT count(*) FROM titles")
	}
	r.wantPlan("scanned again", dir+": in_library The Salt Lantern\n"+deep+": in_library The Drowned Observatory")
	if r.disk() != before {
		t.Error("the import changed a file")
	}
}

// The second form of a book goes to that book, also from a folder of its own,
// and takes the copy that waits for it.
func TestAdoptSecondForm(t *testing.T) {
	r := books(t)
	r.shelf["bk-lantern"] = saltLantern()
	id := r.add("holyarrs:bk-lantern", both())
	r.put("companion-pdf")
	p := r.wantPlan("the scan", "The Salt Lantern: matched The Salt Lantern, 1 m4b ed-a")
	if p.Folders[0].TitleID != id || p.Folders[0].Why != whyJoins {
		t.Errorf("title %d, %s", p.Folders[0].TitleID, p.Folders[0].Why)
	}
	if got := r.adopt(AdoptChoice{Folder: "The Salt Lantern", ID: "holyarrs:bk-lantern"}); got[0].TitleID != id || got[0].Error != "" {
		t.Fatalf("%+v", got)
	}
	r.want("the copies", "The Salt Lantern ebook any in Mara Ellwood/The Salt Lantern (2026) 0 wanted: nothing +0 | "+
		"The Salt Lantern audiobook holyarrs:ed-a in The Salt Lantern 0 in_library: The Salt Lantern/The Salt Lantern.m4b +0", shelfOf)
	r.want("the maps go along", "The Salt Lantern/Maps.pdf", "SELECT relative_path FROM files WHERE role = 'info' AND parent_file_id IS NOT NULL")
}

// What is not certain waits, with the reason in plain words, and a person's
// choice of book, edition and form is kept.
func TestAdoptBooksHeld(t *testing.T) {
	r := books(t)
	r.shelf["bk-lantern"], r.shelf["bk-observatory"] = saltLantern(), observatory()
	for _, c := range []struct{ set, status, why string }{
		{"part-missing", "unsure", "a part seems to be missing"},
		{"order-differs", "unsure", "the file names and the tags give the parts two different orders"},
		{"all-track-01", "matched", whyBookFits},
		{"two-narrators", "matched", whyBookFits},
		{"collection", "unmatched", whyNoBook},
	} {
		r.root = t.TempDir()
		r.exec("UPDATE library_folders SET path = ?", r.root)
		r.put(c.set)
		p := r.scan()
		if len(p.Folders) != 1 || p.Folders[0].Status != c.status || p.Folders[0].Why != c.why {
			t.Errorf("%s: %s, %s", c.set, planLines(p), p.Folders[0].Why)
		}
	}

	// The wrong length holds the audiobook; the ebook alone can come in.
	r.root = t.TempDir()
	r.exec("UPDATE library_folders SET path = ?", r.root)
	long := saltLantern()
	long.Editions[2].LengthMS, long.Editions[3].LengthMS = 40_000_000, 50_000_000
	r.shelf["bk-lantern"] = long
	r.put("both-forms")
	const dir = "Mara Ellwood/The Salt Lantern"
	p := r.wantPlan("too short", dir+": unsure The Salt Lantern, 2 epub+mobi ed-e, 1 m4b")
	if len(p.Folders[0].Book.Forms[1].Evidence) == 0 {
		t.Error("no evidence for the audiobook")
	}
	german, cast := "ed-e-de", "ed-c"
	if got := r.adopt(AdoptChoice{Folder: dir, ID: "holyarrs:bk-lantern", Forms: []AdoptBookChoice{{Key: dir + "/The Salt Lantern.epub", Edition: &german}}}); got[0].Error != "" {
		t.Fatalf("%+v", got)
	}
	r.want("the ebook alone", "The Salt Lantern ebook holyarrs:ed-e-de in "+dir+" 0 in_library: "+dir+"/The Salt Lantern.epub +1", shelfOf)
	p = r.scan()
	if c := p.Folders[0]; c.TitleID == 0 || !c.Book.Forms[0].InLibrary || c.Book.Forms[1].InLibrary {
		t.Errorf("after the ebook: %s", planLines(p))
	}
	if got := r.adopt(AdoptChoice{Folder: dir, ID: "holyarrs:bk-lantern", Forms: []AdoptBookChoice{{Key: dir + "/The Salt Lantern.m4b", Edition: &cast}}}); got[0].Error != "" {
		t.Fatalf("%+v", got)
	}
	r.want("the audiobook as chosen", "holyarrs:ed-c", "SELECT e.source_id FROM versions v JOIN book_editions e ON e.id = v.book_edition_id WHERE v.book_format = 'audiobook'")
}

// Files still on their way wait, whatever is there already.
func TestAdoptHalfCopiedBook(t *testing.T) {
	r := books(t)
	r.shelf["bk-lantern"] = saltLantern()
	r.put("same-names")
	r.settle(r.clock.Add(-30 * time.Second))
	p := r.scan()
	if len(p.Folders) != 1 || p.Folders[0].Status != ArrivingStatus {
		t.Fatalf("fresh files: %s", planLines(p))
	}
	if got := r.adopt(AdoptChoice{Folder: "The Salt Lantern", ID: "holyarrs:bk-lantern"}); got[0].Error == "" {
		t.Errorf("brought in: %+v", got)
	}
	r.settle(r.clock.Add(-time.Hour))
	if err := os.WriteFile(filepath.Join(r.root, "The Salt Lantern/CD2/Track 04.mp3.part"), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p = r.scan(); len(p.Folders) != 1 || p.Folders[0].Status != ArrivingStatus {
		t.Fatalf("one part on its way: %s", planLines(p))
	}
	if err := os.Remove(filepath.Join(r.root, "The Salt Lantern/CD2/Track 04.mp3.part")); err != nil {
		t.Fatal(err)
	}
	r.wantPlan("all there", "The Salt Lantern: matched The Salt Lantern, 6 mp3 ed-a")
}

// Several books in one folder come apart, loose files count too, and files in a
// folder that hold two readings become two copies.
func TestAdoptBooksTogether(t *testing.T) {
	r := books(t)
	r.shelf["bk-lantern"], r.shelf["bk-observatory"] = saltLantern(), observatory()
	r.put("two-narrators")
	if err := bookfiles.Write(r.root, []bookfiles.File{{Path: "The Drowned Observatory.epub", Data: bookfiles.Make("epub", bookfiles.DrownedObservatoryAudio)}}); err != nil {
		t.Fatal(err)
	}
	r.settle(r.clock.Add(-time.Hour))
	p := r.scan()
	var choices []AdoptChoice
	for _, c := range p.Folders {
		if c.Status != "matched" {
			t.Fatalf("%s: %s", planLines(p), c.Why)
		}
		choices = append(choices, AdoptChoice{Folder: c.Folder, ID: c.Match.ID})
	}
	for _, got := range r.adopt(choices...) {
		if got.Error != "" {
			t.Fatalf("%+v", got)
		}
	}
	r.want("the books", "The Drowned Observatory ebook any in  0 in_library: The Drowned Observatory.epub +0"+
		" | The Salt Lantern audiobook holyarrs:ed-c in The Salt Lantern 1 in_library: The Salt Lantern/The Salt Lantern (Full Cast).m4b +0"+
		" | The Salt Lantern audiobook holyarrs:ed-a in The Salt Lantern 1 in_library: The Salt Lantern/The Salt Lantern (Imogen Vale).m4b +0", shelfOf)
	r.wantPlan("again", "The Salt Lantern: in_library The Salt Lantern\nThe Drowned Observatory.epub: in_library The Drowned Observatory")
}
