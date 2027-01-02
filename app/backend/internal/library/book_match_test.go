package library

import (
	"path"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

const saltDir = "Mara Ellwood/The Salt Lantern"

// one scans a folder that holds only this file, with what the metadata server
// says about The Salt Lantern.
func (r *bookRig) one(rel string, b bookfiles.Book, known metadata.Book) AdoptCandidate {
	r.t.Helper()
	r.root = r.t.TempDir()
	r.exec("UPDATE library_folders SET path = ?", r.root)
	r.shelf["bk-lantern"] = known
	if err := bookfiles.Write(r.root, []bookfiles.File{{Path: rel, Data: bookfiles.Make(path.Ext(rel), b)}}); err != nil {
		r.t.Fatal(err)
	}
	r.settle(r.clock.Add(-time.Hour))
	p := r.scan()
	if len(p.Folders) != 1 || p.Folders[0].Book == nil {
		r.t.Fatalf("%s: %s", rel, planLines(p))
	}
	return p.Folders[0]
}

func result(list []BookEvidence, what string) string {
	if at := slices.IndexFunc(list, func(e BookEvidence) bool { return e.What == what }); at >= 0 {
		return list[at].Result
	}
	return ""
}

// A folder that fits does not speak over tags that name another book.
func TestTagsAgainstFolder(t *testing.T) {
	r := books(t)
	audio := func(change func(b *bookfiles.Book)) bookfiles.Book {
		b := bookfiles.SaltLanternAudio
		change(&b)
		return b
	}
	for _, c := range []struct {
		what, file, title, author, status, why string
		tags                                   bookfiles.Book
	}{
		{"another book", "The Glass Harbour.epub", EvidenceDiffers, EvidenceDiffers, "unsure", whyOtherTitle,
			bookfiles.Book{Title: "The Glass Harbour", Authors: []string{"Jon Farrow"}, Language: "en"}},
		{"another author", "x.m4b", EvidenceFits, EvidenceDiffers, "unsure", whyOtherAuthor, audio(func(b *bookfiles.Book) { b.Authors = []string{"Jon Farrow"} })},
		{"another title", "x.m4b", EvidenceDiffers, EvidenceFits, "unsure", whyOtherTitle, audio(func(b *bookfiles.Book) { b.Title = "The Glass Harbour" })},
		{"the reader as author", "x.m4b", EvidenceFits, EvidenceFits, "unsure", whyTwoReadings,
			audio(func(b *bookfiles.Book) { b.Authors, b.Narrators = []string{"Imogen Vale"}, nil })},
		{"the series as title", "x.m4b", EvidenceFits, EvidenceFits, "matched", whyBookFits, audio(func(b *bookfiles.Book) { b.Title = "The Tidewater Lamps" })},
		{"no tags", "x.m4b", EvidenceFits, EvidenceFits, "unsure", whyTwoReadings, bookfiles.Book{}},
	} {
		got := r.one(saltDir+"/"+c.file, c.tags, saltLantern())
		if e := got.Book.Evidence; got.Status != c.status || got.Why != c.why || result(e, "title") != c.title || result(e, "author") != c.author {
			t.Errorf("%s: %s, %s, %+v", c.what, got.Status, got.Why, e)
		}
	}
}

// An edition by the same reader that the running time rules out is not
// forgotten because another one says nothing about itself.
func TestLengthAgainstBlankEdition(t *testing.T) {
	r := books(t)
	b := saltLantern()
	b.Editions[2].LengthMS, b.Editions[3].Narrators = 36_000_000, nil
	got := r.one(saltDir+"/x.m4b", bookfiles.SaltLanternAudio, b)
	form := got.Book.Forms[0]
	if got.Status != "unsure" || got.Why != whyNoReading || form.Why != whyNoReading || form.Edition != "" || result(form.Evidence, "length") != EvidenceDiffers || result(form.Evidence, "narrator") != EvidenceFits {
		t.Errorf("%s, %s, %+v", got.Status, got.Why, form)
	}
	b.Editions[3].LengthMS = 10_000 // now the other one is as long as the file
	if got = r.one(saltDir+"/x.m4b", bookfiles.SaltLanternAudio, b); got.Status != "matched" || got.Book.Forms[0].Edition != "ed-c" {
		t.Errorf("%s, %s, %+v", got.Status, got.Why, got.Book.Forms[0])
	}
}

// "Rivergate, Vol. 2" has the title of the first volume, so it waits when
// nothing known of the book says which volume it is.
func TestVolumeOfNoKnownSeries(t *testing.T) {
	r := books(t)
	lamps := saltLantern().Series
	for _, c := range []struct {
		what, file, tag, status, why string
		series                       []metadata.BookPlace
	}{
		{"by its name", "The Salt Lantern/The Salt Lantern, Vol. 2.epub", "The Salt Lantern", "unsure", whyOtherVolume, nil},
		{"by a name that is only a volume", "The Salt Lantern/Vol. 2.epub", "The Salt Lantern", "unsure", whyOtherVolume, nil},
		{"by its tag", "The Salt Lantern/x.epub", "The Salt Lantern, Vol. 2", "unsure", whyOtherVolume, nil},
		{"by its tag, first of a known series", "The Salt Lantern/x.epub", "The Salt Lantern, Vol. 2", "unsure", whyOtherVolume, lamps},
		{"the volume the book is", "The Salt Lantern/x.epub", "The Salt Lantern, Vol. 1", "matched", whyBookFits, lamps},
		{"a place in a series of another name", "The Tidewater Lamps/Book 1 - The Salt Lantern/x.epub", "The Salt Lantern (The Tidewater Lamps, Book 1)", "matched", whyBookFits, nil},
		{"no volume", "The Salt Lantern/x.epub", "The Salt Lantern", "matched", whyBookFits, nil},
	} {
		b := saltLantern()
		b.Series = c.series
		got := r.one("Mara Ellwood/"+c.file, bookfiles.Book{Title: c.tag, Authors: []string{"Mara Ellwood"}, Language: "en"}, b)
		if got.Status != c.status || got.Why != c.why {
			t.Errorf("%s: %s, %s, %+v", c.what, got.Status, got.Why, got.Book.Evidence)
		}
	}
}
