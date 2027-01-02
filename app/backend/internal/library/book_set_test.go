package library

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// setShelf is a bookShelf whose authors and series the test writes.
type setShelf struct {
	bookShelf
	pages  []metadata.BookAuthor
	series metadata.BookSeries
	err    error
}

func (b *setShelf) Author(_ context.Context, _ string, page int) (metadata.BookAuthor, error) {
	if page > len(b.pages) {
		return metadata.BookAuthor{}, cmp.Or(b.err, errShelfDown)
	}
	return b.pages[page-1], b.err
}

func (b *setShelf) Series(context.Context, string) (metadata.BookSeries, error) {
	return b.series, b.err
}

func at(series, position string, order float64, main bool) []metadata.BookPlace {
	return []metadata.BookPlace{{ID: series, Name: "Name of " + series, Position: position, Sort: &order, Main: main}}
}

// setText writes a page as "group: position name [copies]".
func setText(s BookSet) string {
	var out []string
	for _, g := range s.Groups {
		row := g.Name + ":"
		for _, b := range g.Books {
			row += " " + strings.TrimSpace(b.Position+" "+b.Name)
			if b.TitleID != 0 {
				row += " ["
				for i, c := range b.Copies {
					if i > 0 {
						row += " "
					}
					row += c.Format + " " + c.State
				}
				row += "]"
			}
			if b.OutAt != nil {
				row += " out " + b.OutAt.Format("2006-01-02") + " " + b.OutPrecision
			}
			row += ";"
		}
		out = append(out, row)
	}
	return strings.Join(out, " | ")
}

func (r *bookRig) set(series bool, id string) BookSet {
	r.t.Helper()
	s, err := r.BookSetOf(r.ctx, series, id, func(s []string) []string { return s })
	if err != nil {
		r.t.Fatal(id, err)
	}
	return s
}

func setRig(t *testing.T) (*bookRig, *setShelf) {
	r := books(t)
	r.shelf["bk-buoy"] = buoy()
	shelf := &setShelf{bookShelf: r.shelf}
	r.Books = shelf
	r.clock = r.clock.AddDate(2, 0, 0)
	return r, shelf
}

func TestBookAuthorPage(t *testing.T) {
	r, shelf := setRig(t)
	lamp := r.add("holyarrs:bk-lantern", both())
	r.add("holyarrs:bk-buoy", BookAddOptions{Forms: []BookForm{{Format: "ebook"}}})
	if _, err := writeRow(r, `INSERT INTO files (created_at, created_by, updated_at, updated_by, slot_ids, version_id, relative_path, size, added_at, origin, placed_by)
		SELECT s.created_at, '{}', s.created_at, '{}', json_array(s.id), v.id, 'lamp.EPUB', 5, s.created_at, 'found', 'none' FROM slots s JOIN versions v ON v.id = s.version_id WHERE v.title_id = ? AND v.book_format = 'ebook'`, lamp); err != nil {
		t.Fatal(err)
	}
	// writeRow links every Slot of the book: the audiobook has no file.
	if err := r.Store.Write(r.ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE slots SET file_id = NULL, state = 'wanted' WHERE version_id IN (SELECT id FROM versions WHERE book_format = 'audiobook')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	page := func(rows ...metadata.BookRow) metadata.BookAuthor {
		a := metadata.BookAuthor{ID: "au-1", Name: "Mara Ellwood", Overview: "Keeps a lamp.", Series: []metadata.BookSeriesRow{{ID: "se-1", Name: "The Tidewater Lamps"}}}
		a.TotalPages, a.TotalResults, a.Books = 3, 9, rows
		return a
	}
	shelf.pages = []metadata.BookAuthor{
		page(metadata.BookRow{ID: "bk-late", Title: "Late Storm", FirstPublished: "2019"}, metadata.BookRow{ID: "bk-ten", Title: "Tenth Lamp", Series: at("se-1", "10", 10, true)},
			metadata.BookRow{ID: "bk-adult", Title: "After Hours", Adult: true}, metadata.BookRow{ID: "bk-lantern", Title: "Old Title", Series: at("se-1", "2", 2, true)}),
		page(metadata.BookRow{ID: "bk-between", Title: "Between Lamps", Series: at("se-1", "1.5", 1.5, true), HasEbook: true}, metadata.BookRow{ID: "bk-early", Title: "Early Storm", FirstPublished: "2001-05"},
			metadata.BookRow{ID: "bk-next", Title: "Next Year", FirstPublished: fmt.Sprint(r.clock.Year() + 1)}),
	}
	// Page 3 does not answer: its books are counted, not lost without a word.
	// The buoy is in the Library only, and the Library's own name wins.
	const want = "The Tidewater Lamps: 1.5 Between Lamps; 2 The Quiet Buoy [ebook missing]; 2 The Salt Lantern [ebook here audiobook missing]; 10 Tenth Lamp; | : Early Storm; Late Storm; Next Year out "
	got := r.set(false, "holyarrs:au-1")
	if s := setText(got); s != fmt.Sprintf("%s%d-12-31 year;", want, r.clock.Year()+1) {
		t.Errorf("%s", s)
	}
	if got.Name != "Mara Ellwood" || got.Overview == "" || got.More != 2 || got.LibraryOnly || got.Groups[0].ID != "holyarrs:se-1" {
		t.Errorf("%+v", got)
	}
	if c := got.Groups[0].Books[2].Copies[0]; c.Type != "epub" || c.Size != 5 || c.Parts != 1 {
		t.Errorf("copy %+v", c)
	}
	if c := got.Groups[0].Books[2].Copies[1]; len(c.Narrators) != 1 || c.Narrators[0] != "Imogen Vale" {
		t.Errorf("copy %+v", c)
	}

	// By its number, while the server is silent: what the Library has.
	row := r.list("SELECT id FROM book_authors WHERE source_id = 'holyarrs:au-1'")
	shelf.err = errShelfDown
	got = r.set(false, row)
	if s := setText(got); s != "The Tidewater Lamps: 1.5 The Salt Lantern [ebook here audiobook missing]; 2 The Quiet Buoy [ebook missing];" || !got.LibraryOnly || got.Name != "Mara Ellwood" {
		t.Errorf("%s %+v", s, got)
	}
	// Nothing of it here and no answer is an error, not an empty page.
	if _, err := r.BookSetOf(r.ctx, false, "holyarrs:au-none", nil); !errors.Is(err, errShelfDown) {
		t.Error(err)
	}
	for _, id := range []string{"", "0", "-1", "999", "au-1", "isbn:1", "holyarrs:", "holyarrs:a/b"} {
		if _, err := r.BookSetOf(r.ctx, false, id, nil); !errors.Is(err, metadata.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// A series the server merged into another keeps the books stored under the old
// id, each once, and a second narration is one more copy.
func TestBookSeriesPage(t *testing.T) {
	r, shelf := setRig(t)
	id := r.add("holyarrs:bk-lantern", both())
	marsh := r.list("SELECT id FROM book_editions WHERE title_id = ? AND narrators LIKE '%Marsh%'", id)
	var edition int64
	if _, err := fmt.Sscan(marsh, &edition); err != nil {
		t.Fatal(marsh, err)
	}
	if _, err := AddVersion(r.ctx, r.Store, id, VersionInput{BookFormat: mediafiles.BookAudiobook, BookEditionID: edition}, nil, r.clock, domain.System); err != nil {
		t.Fatal(err)
	}
	r.add("holyarrs:bk-buoy", BookAddOptions{Forms: []BookForm{{Format: "ebook"}}})
	shelf.series = metadata.BookSeries{ID: "se-new", MergedFrom: []string{"se-1"}, Name: "Lamps, Collected", Authors: []metadata.BookAuthorName{{ID: "au-1", Name: "Mara Ellwood"}, {ID: "au-2", Name: "Ines Calloway"}},
		Books: []metadata.BookRow{{ID: "bk-both", Title: "One to Three", Series: at("se-new", "1-3", 1, true)}, {ID: "bk-lantern", Title: "The Salt Lantern", Series: append(at("se-9", "7", 7, true), at("se-new", "1.5", 1.5, false)...)}}}
	const want = "Lamps, Collected: 1-3 One to Three; 1.5 The Salt Lantern [ebook missing audiobook missing audiobook missing]; 2 The Quiet Buoy [ebook missing];"
	for _, ask := range []string{"holyarrs:se-1", "holyarrs:se-new", r.list("SELECT id FROM book_series WHERE source_id = 'holyarrs:se-1'")} {
		got := r.set(true, ask)
		if s := setText(got); s != want {
			t.Errorf("%s: %s", ask, s)
		}
		if got.ID != "holyarrs:se-new" || len(got.Authors) != 2 || got.Authors[1].ID != "holyarrs:au-2" {
			t.Errorf("%s: %+v", ask, got)
		}
	}
	// A series the server dropped keeps what the Library knows of it.
	shelf.err = metadata.ErrNotFound
	if got := r.set(true, "holyarrs:se-1"); got.LibraryOnly || got.Name != "The Tidewater Lamps" || len(got.Authors) != 2 {
		t.Errorf("%+v", got)
	}
}
