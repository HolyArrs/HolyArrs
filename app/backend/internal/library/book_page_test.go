package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

var errShelfDown = errors.New("no answer")

func (b bookShelf) Author(_ context.Context, id string, _ int) (metadata.BookAuthor, error) {
	if b == nil || len(b["down"].ID) > 0 {
		return metadata.BookAuthor{}, errShelfDown
	}
	out := metadata.BookAuthor{ID: id}
	out.Books = []metadata.BookRow{{ID: "bk-lantern", Title: "The Salt Lantern"}, {ID: "bk-buoy", Title: "Old Name Of A Buoy"},
		{ID: "bk-gull", Title: "Gull Weather", FirstPublished: "2011"}, {ID: "bk-late", Title: "After Hours", Adult: true}}
	return out, nil
}

func (b bookShelf) Series(_ context.Context, id string) (metadata.BookSeries, error) {
	if len(b["down"].ID) > 0 {
		return metadata.BookSeries{}, errShelfDown
	}
	at := func(n string) []metadata.BookPlace {
		return []metadata.BookPlace{{ID: "se-9", Position: "4"}, {ID: id, Position: n}}
	}
	return metadata.BookSeries{ID: id, Books: []metadata.BookRow{{ID: "bk-first", Title: "First Lamp", FirstPublished: "2009-05", Series: at("1")},
		{ID: "bk-lantern", Title: "The Salt Lantern", Series: at("1.5")}, {ID: "bk-buoy", Title: "Old Name Of A Buoy", Series: at("2")}}}, nil
}

// buoy is the next book of lantern's series, with an ebook that is out.
func buoy() metadata.Book {
	b := lantern()
	place := 2.0
	b.ID, b.Title, b.Subtitle, b.OtherNames, b.IDs, b.FirstPublished = "bk-buoy", "The Quiet Buoy", "", nil, nil, "2020-01-01"
	b.Series = []metadata.BookPlace{{ID: "se-1", Name: "The Tidewater Lamps", Position: "2", Sort: &place, Main: true}}
	b.PreferredAudiobook, b.PreferredEbook, b.Editions = "", "ed-b", []metadata.BookEdition{{ID: "ed-b", Format: "ebook", Title: b.Title, Language: "en", Published: "2020-01-01"}}
	return b
}

func shelfText(s *BookShelf) string {
	if s == nil {
		return ""
	}
	out := []string{}
	for _, b := range s.Books {
		row := b.Position + " " + b.Name
		for _, f := range b.Forms {
			row += " " + f.Format
			if f.Here {
				row += "+"
			}
		}
		out = append(out, row)
	}
	return strings.Join(out, "|")
}

func TestBookShelves(t *testing.T) {
	r := books(t)
	r.shelf["bk-buoy"] = buoy()
	id := r.add("holyarrs:bk-lantern", both())
	next := r.add("holyarrs:bk-buoy", BookAddOptions{Forms: []BookForm{{Format: "ebook"}}})
	if _, err := writeRow(r, `INSERT INTO files (created_at, created_by, updated_at, updated_by, slot_ids, version_id, relative_path, size, added_at, origin, placed_by)
		SELECT s.created_at, '{}', s.created_at, '{}', json_array(s.id), v.id, 'buoy.epub', 5, s.created_at, 'found', 'none' FROM slots s JOIN versions v ON v.id = s.version_id WHERE v.title_id = ?`, next); err != nil {
		t.Fatal(err)
	}
	got, err := r.ShelvesOfBook(r.ctx, id, func(s []string) []string { return s })
	if err != nil {
		t.Fatal(err)
	}
	// The Library's own name and forms win over the server's, the book itself
	// is left out, and a book is on one shelf only.
	if s := shelfText(got.Set); s != "1 First Lamp|2 The Quiet Buoy ebook+" || got.Set.Name != "The Tidewater Lamps" {
		t.Errorf("series %q", s)
	}
	if s := shelfText(got.Author); s != " Gull Weather" || got.Author.Name != "Mara Ellwood" || got.LibraryOnly {
		t.Errorf("author %q %v", s, got.LibraryOnly)
	}
	r.shelf["down"] = metadata.Book{ID: "down"}
	if got, err = r.ShelvesOfBook(r.ctx, id, func(s []string) []string { return s }); err != nil || !got.LibraryOnly {
		t.Fatal(got, err)
	}
	if s := shelfText(got.Set); s != "2 The Quiet Buoy ebook+" || got.Author != nil {
		t.Errorf("without the server %q %+v", s, got.Author)
	}
}

// A book the metadata server merged with another is on a shelf once, under the
// Library's name, also when the server still lists it by its old id.
func TestBookShelvesMerged(t *testing.T) {
	r := books(t)
	merged := buoy()
	merged.ID, merged.MergedFrom = "bk-buoy-2", []string{"bk-buoy"}
	r.shelf["bk-buoy"] = buoy()
	id := r.add("holyarrs:bk-lantern", both())
	next := r.add("holyarrs:bk-buoy", BookAddOptions{Forms: []BookForm{{Format: "ebook"}}})
	r.shelf["bk-buoy"], r.shelf["bk-buoy-2"] = merged, merged
	r.refresh(next)
	r.want("both ids are kept", "bk-buoy-2 bk-buoy", fmt.Sprintf("SELECT json_extract(source_ids, '$.%s') || ' ' || json_extract(source_ids, '$.%s') FROM titles WHERE id = %d", mediafiles.BookIDKey, mediafiles.BookWasKey, next))
	got, err := r.ShelvesOfBook(r.ctx, id, func(s []string) []string { return s })
	if err != nil {
		t.Fatal(err)
	}
	if s := shelfText(got.Set); s != "1 First Lamp|2 The Quiet Buoy ebook" {
		t.Errorf("series %q", s)
	}
}

// A copy says which of its parts are not there: one that was never seen as a
// doubt, one that went away as a missing file.
func TestBookPageUnsureParts(t *testing.T) {
	r := heard(t, func(r *bookRig) {
		for _, n := range []int{1, 2, 4, 5} {
			r.write(fmt.Sprintf("%02d.mp3", n), n, 5+n)
		}
	})
	parts := func(names bool) (doubts, files string) {
		t.Helper()
		p, err := BookPageOf(r.ctx, r.Store.Read(), 1, names)
		if err != nil || len(p.Copies) != 1 {
			t.Fatal(p, err)
		}
		for _, d := range p.Copies[0].Doubts {
			doubts += d.Kind + ":" + d.Detail + " "
		}
		for _, f := range p.Copies[0].Files {
			files += fmt.Sprintf("%d %s|", f.Part, f.State)
		}
		return doubts, files
	}
	if d, f := parts(true); d != "part_missing:track 3 is not there " || f != "1 present|2 present|3 present|4 present|" {
		t.Errorf("%q %q", d, f)
	}
	if d, _ := parts(false); d != "part_missing: " {
		t.Errorf("for who may not see files %q", d)
	}
	if err := os.Remove(filepath.Join(r.root, saltDir, "01.mp3")); err != nil {
		t.Fatal(err)
	}
	r.rescan(RescanResult{Missing: 1})
	if d, f := parts(true); d != "part_missing:track 3 is not there " || f != "1 missing|2 present|3 present|4 present|" {
		t.Errorf("after the first part went %q %q", d, f)
	}
}

// Another narration comes out on another day: picking it moves the gate, and
// two copies never want the same one.
func TestPickAnotherEdition(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", both())
	page := func() BookPage {
		t.Helper()
		p, err := BookPageOf(r.ctx, r.Store.Read(), id, true)
		if err != nil || len(p.Copies) != 2 || p.Copies[1].Format != "audiobook" {
			t.Fatal(p, err)
		}
		return p
	}
	edition := func(p BookPage, narrator string) int64 {
		for _, e := range p.Editions {
			if len(e.Narrators) > 0 && e.Narrators[0] == narrator {
				return e.ID
			}
		}
		t.Fatal("no narration by", narrator)
		return 0
	}
	p := page()
	audio, vale, marsh := p.Copies[1], edition(p, "Imogen Vale"), edition(p, "Lucia Marsh")
	if audio.PickedID != 0 || audio.ShownID != vale || audio.OutPrecision != "day" {
		t.Fatalf("%+v", audio)
	}
	r.clock = r.clock.AddDate(1, 0, 0)
	if err := r.BookGatesPass(r.ctx); err != nil {
		t.Fatal(err)
	}
	pick := func(version, edition int64) error {
		_, err := r.EditVersion(r.ctx, id, version, VersionChange{BookEditionID: &edition}, domain.System)
		return err
	}
	const state = "SELECT s.state FROM slots s JOIN versions v ON v.id = s.version_id WHERE v.book_format = 'audiobook' ORDER BY v.id"
	r.want("the first narration is out", "wanted", state)
	r.clock = r.clock.AddDate(-1, 5, 0) // after the first narration, before the second
	if err := pick(audio.VersionID, marsh); err != nil {
		t.Fatal(err)
	}
	r.want("the second is not", "not_out_yet", state)
	if a := page().Copies[1]; a.PickedID != marsh || a.ShownID != marsh || a.OutPrecision != "month" {
		t.Errorf("%+v", a)
	}
	if err := pick(audio.VersionID, 0); err != nil || page().Copies[1].PickedID != 0 {
		t.Error("any narration again", err)
	}
	r.want("open again", "wanted", state)
	v, err := AddVersion(r.ctx, r.Store, id, VersionInput{BookFormat: "audiobook", BookEditionID: marsh}, nil, r.clock, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if err := pick(audio.VersionID, marsh); !errors.Is(err, ErrBookFormTwice) {
		t.Error("the same narration twice", err)
	}
	if err := pick(v.ID, 0); !errors.Is(err, ErrBookFormTwice) {
		t.Error("any narration twice", err)
	}
	if err := pick(p.Copies[0].VersionID, vale); !errors.Is(err, mediafiles.ErrBookEdition) {
		t.Error("a narration for an ebook", err)
	}
}

// writeRow runs one statement and links the Slots of the Title to its file.
func writeRow(r *bookRig, query string, title int64) (int64, error) {
	var id int64
	err := r.Store.Write(r.ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(query, title)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		_, err = tx.Exec("UPDATE slots SET file_id = ?, state = 'in_library' WHERE version_id IN (SELECT id FROM versions WHERE title_id = ?)", id, title)
		return err
	})
	return id, err
}
