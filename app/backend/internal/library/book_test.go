package library

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// bookShelf is a BookSource that knows a few made-up books, each by every id
// it was given.
type bookShelf map[string]metadata.Book

func (b bookShelf) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	if out, ok := b[id]; ok {
		return out, nil
	}
	return metadata.Book{}, metadata.ErrNotFound
}

func (b bookShelf) BookBy(ctx context.Context, site, value, lang string) (metadata.Book, error) {
	return b.Book(ctx, site+":"+value, lang)
}

// Search finds the books whose title, authors and series hold every word asked for.
func (b bookShelf) Search(_ context.Context, q metadata.BookQuery) (metadata.BookPage, error) {
	var out metadata.BookPage
	for _, id := range slices.Sorted(maps.Keys(b)) {
		x := b[id]
		if x.ID != id {
			continue
		}
		all := x.Title + " " + strings.Join(x.OtherNames, " ")
		for _, a := range x.Authors {
			all += " " + a.Name
		}
		for _, s := range x.Series {
			all += " " + s.Name
		}
		hit := q.Text != "" || slices.ContainsFunc(x.Editions, func(e metadata.BookEdition) bool {
			return q.ISBN != "" && slices.Contains(e.ISBNs, q.ISBN) || q.ASIN != "" && slices.Contains(e.ASINs, q.ASIN)
		})
		for _, w := range strings.Fields(strings.ToLower(q.Text + " " + q.Author)) {
			hit = hit && strings.Contains(strings.ToLower(all), w)
		}
		if hit {
			out.Books = append(out.Books, metadata.BookRow{ID: x.ID, Title: x.Title, Subtitle: x.Subtitle, Authors: x.Authors, Series: x.Series, Language: x.Language, FirstPublished: x.FirstPublished})
		}
	}
	return out, nil
}

func (b bookShelf) Cover(metadata.Book) string { return "" }

func (b bookShelf) Photo(metadata.BookAuthor) string { return "" }

// lantern is a book whose ebook is out and whose audiobook comes in March.
func lantern() metadata.Book {
	place := 1.5
	return metadata.Book{ID: "bk-lantern", Title: "The Salt Lantern", Subtitle: "A Novel", OtherNames: []string{"Die Salzlaterne"}, Language: "en",
		FirstPublished: "2026-10-01", Authors: []metadata.BookAuthorName{{ID: "au-1", Name: "Mara Ellwood"}, {ID: "au-2", Name: "Oren Pike"}},
		Series:         []metadata.BookPlace{{ID: "se-1", Name: "The Tidewater Lamps", Position: "1.5", Sort: &place, Main: true}},
		IDs:            map[string]string{"goodreads": "900011", "imdb": "tt0000011"},
		PreferredEbook: "ed-e", PreferredAudiobook: "ed-a",
		Editions: []metadata.BookEdition{
			{ID: "ed-e", Format: "ebook", Title: "The Salt Lantern", Language: "en", Published: "2026-10-01", ISBNs: []string{"9780001100015"}},
			{ID: "ed-e-de", Format: "ebook", Title: "Die Salzlaterne", Language: "de", Published: "2026-09-01"},
			{ID: "ed-a", Format: "audiobook", Title: "The Salt Lantern", Language: "en", Published: "2027-03-02", ASINs: []string{"B0FAKE0002"}, Narrators: []string{"Imogen Vale"}},
			{ID: "ed-c", Format: "audiobook", Title: "The Salt Lantern", Language: "en", Published: "2027-06", ASINs: []string{"B0FAKE0003"}, Narrators: []string{"Lucia Marsh"}},
			{ID: "ed-p", Format: "print", Title: "The Salt Lantern", Published: "2026-10-01"}},
		EditionsComplete: true}
}

// bookRig is a Library with a books folder and a clock that can be moved.
type bookRig struct {
	*Service
	t     *testing.T
	ctx   context.Context
	shelf bookShelf
	root  string
	clock time.Time
}

func books(t *testing.T) *bookRig {
	t.Helper()
	t.Setenv("HOLYARRS_FLAGS", "books")
	s := open(t)
	r := &bookRig{t: t, ctx: context.Background(), shelf: bookShelf{"bk-lantern": lantern()}, root: t.TempDir(), clock: now}
	r.Service = &Service{Store: s, Queue: jobs.New(s, jobs.Options{}), Books: r.shelf, Now: func() time.Time { return r.clock }}
	if _, err := AddFolder(r.ctx, s, FolderInput{Path: r.root, Kind: "book", Label: "Books"}, nil, domain.System); err != nil {
		t.Fatal(err)
	}
	return r
}

func both() BookAddOptions {
	return BookAddOptions{Forms: []BookForm{{Format: "ebook"}, {Format: "audiobook"}}}
}

func (r *bookRig) add(id string, opt BookAddOptions) int64 {
	r.t.Helper()
	titleID, job, err := r.AddBook(r.ctx, id, opt, domain.System)
	if err != nil || titleID == 0 || job == 0 {
		r.t.Fatalf("add %s: title %d, job %d, %v", id, titleID, job, err)
	}
	return titleID
}

func (r *bookRig) refresh(id int64) RefreshOutcome {
	r.t.Helper()
	out, err := r.RefreshTitle(r.ctx, id, domain.System, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// list is one text column of every row a query answers, joined by " | ".
func (r *bookRig) list(query string, args ...any) string {
	r.t.Helper()
	rows, err := r.Store.Read().Query(query, args...)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, v)
	}
	return strings.Join(out, " | ")
}

func (r *bookRig) want(what, want, query string, args ...any) {
	r.t.Helper()
	if got := r.list(query, args...); got != want {
		r.t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

const (
	slotStates = `SELECT v.label || ' ' || s.state FROM slots s JOIN versions v ON v.id = s.version_id WHERE v.title_id = ? ORDER BY v.id`
	picks      = `SELECT v.label || ' ' || coalesce(e.source_id || iif(e.dropped_at IS NULL, '', ' dropped'), 'any') FROM versions v LEFT JOIN book_editions e ON e.id = v.book_edition_id WHERE v.title_id = ? ORDER BY v.id`
	editionIDs = `SELECT source_id FROM book_editions WHERE title_id = ? ORDER BY source_id`
)

// An added book has one Item, a Version for each form, its editions without
// the printed one, its authors in order and its place in the series.
func TestAddBook(t *testing.T) {
	r := books(t)
	opt := both()
	opt.Forms = append(opt.Forms, BookForm{Format: "audiobook", EditionID: "ed-c"})
	opt.WhyAdded = "author_follow"
	id := r.add("holyarrs:bk-lantern", opt)
	r.want("the title", `The Salt Lantern 2026 released author_follow {"asin":"B0FAKE0002","goodreads":"900011","holyarrs":"bk-lantern","isbn":"9780001100015","isbns":"9780001100015"}`,
		"SELECT name || ' ' || year || ' ' || status || ' ' || why_added || ' ' || source_ids FROM titles WHERE id = ?", id)
	r.want("the items", "book", "SELECT kind FROM items WHERE title_id = ?", id)
	r.want("the copies", "Ebook ebook 1 | Audiobook audiobook 0 | Audiobook 2 audiobook 0", "SELECT label || ' ' || book_format || ' ' || is_main FROM versions WHERE title_id = ? ORDER BY id", id)
	r.want("the folders", "Mara Ellwood/The Salt Lantern (2026) | Mara Ellwood/The Salt Lantern (2026) [Audiobook] | Mara Ellwood/The Salt Lantern (2026) [Audiobook 2]",
		"SELECT folder_name FROM versions WHERE title_id = ? ORDER BY id", id)
	r.want("the picks", "Ebook any | Audiobook any | Audiobook 2 holyarrs:ed-c", picks, id)
	r.want("the editions", "holyarrs:ed-a | holyarrs:ed-c | holyarrs:ed-e | holyarrs:ed-e-de", editionIDs, id)
	r.want("the authors", "Ellwood, Mara | Pike, Oren", "SELECT a.sort_name FROM book_authors a JOIN book_author_titles l ON l.author_id = a.id WHERE l.title_id = ? ORDER BY l.position", id)
	r.want("the series", "The Tidewater Lamps 1.5 1.5 1", "SELECT b.name || ' ' || l.position || ' ' || l.sort_position || ' ' || l.is_main FROM book_series b JOIN book_series_titles l ON l.series_id = b.id WHERE l.title_id = ?", id)
	r.want("the slots", "Ebook wanted | Audiobook not_out_yet | Audiobook 2 not_out_yet", slotStates, id)
}

// The same book asked for again, by an id it had before a merge, by another
// site's id or as the server's double, is never a second Title. A refused add
// leaves nothing behind.
func TestAddBookMakesNoDoubles(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", both())
	merged := lantern()
	merged.ID, merged.MergedFrom, merged.IDs = "bk-new", []string{"bk-lantern"}, nil
	double := lantern()
	double.ID = "bk-double" // the same goodreads id, not merged yet
	r.shelf["bk-new"], r.shelf["isbn:9780001100015"], r.shelf["bk-double"] = merged, lantern(), double
	for _, ask := range []string{"holyarrs:bk-lantern", "isbn:9780001100015", "holyarrs:bk-new", "holyarrs:bk-double"} {
		_, _, err := r.AddBook(r.ctx, ask, both(), domain.System)
		var there *BookAlreadyAddedError
		if !errors.As(err, &there) || there.TitleID != id {
			t.Errorf("%s: %v", ask, err)
		}
	}
	// The refresh takes the new id; the old one still finds the book.
	r.shelf["bk-lantern"] = merged
	r.refresh(id)
	r.want("the ids", "bk-new after bk-lantern", "SELECT json_extract(source_ids, '$.holyarrs') || ' after ' || json_extract(source_ids, '$.holyarrs_was') FROM titles WHERE id = ?", id)
	old := lantern()
	old.IDs = nil
	r.shelf["bk-lantern"] = old
	if _, _, err := r.AddBook(r.ctx, "holyarrs:bk-lantern", both(), domain.System); err == nil {
		t.Error("the id from before the merge made a second book")
	}
	for ask, want := range map[string]error{"tmdb:1": ErrBadBookID, "holyarrs:": ErrBadBookID, "holyarrs:none": metadata.ErrNotFound} {
		if _, _, err := r.AddBook(r.ctx, ask, both(), domain.System); !errors.Is(err, want) {
			t.Errorf("%s: %v", ask, err)
		}
	}
	other := metadata.Book{ID: "bk-other", Title: "Another", Editions: []metadata.BookEdition{}}
	r.shelf["bk-other"] = other
	for name, forms := range map[string][]BookForm{"none": nil, "print": {{Format: "print"}}, "twice": {{Format: "ebook"}, {Format: "ebook"}},
		"an edition of the other form": {{Format: "ebook", EditionID: "ed-a"}}} {
		r.shelf["bk-other"] = metadata.Book{ID: "bk-other", Title: "Another", Editions: lantern().Editions}
		if _, _, err := r.AddBook(r.ctx, "holyarrs:bk-other", BookAddOptions{Forms: forms}, domain.System); err == nil {
			t.Errorf("forms %s: accepted", name)
		}
	}
	r.want("the books", "The Salt Lantern", "SELECT name FROM titles")
	r.want("the authors", "Mara Ellwood | Oren Pike", "SELECT name FROM book_authors ORDER BY id")
}

// Two books the server merges into one stay two Titles with their own ids.
func TestMergedBooksKeepTheirOwnIDs(t *testing.T) {
	r := books(t)
	r.shelf["bk-two"] = metadata.Book{ID: "bk-two", Title: "Lantern Two", Editions: []metadata.BookEdition{}}
	first, second := r.add("holyarrs:bk-lantern", both()), r.add("holyarrs:bk-two", both())
	merged := lantern()
	merged.MergedFrom = []string{"bk-two"}
	r.shelf["bk-two"] = merged
	r.refresh(second)
	r.want("the ids", "bk-lantern | bk-two", "SELECT json_extract(source_ids, '$.holyarrs') FROM titles WHERE id IN (?, ?) ORDER BY id", first, second)
}

// Each form opens on its own day: the ebook when it is out, the audiobook in
// March. A date that moves later closes it again, and a form without a day of
// its own never stays closed.
func TestBookGateIsPerForm(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", both())
	r.want("at the start", "Ebook wanted | Audiobook not_out_yet", slotStates, id)
	pass := func(day string) {
		t.Helper()
		r.clock = *d(day)
		if err := errors.Join(r.GatesPass(r.ctx), r.BookGatesPass(r.ctx)); err != nil {
			t.Fatal(err)
		}
	}
	pass("2027-03-01")
	r.want("the day before", "Ebook wanted | Audiobook not_out_yet", slotStates, id)
	t.Setenv("HOLYARRS_FLAGS", "")
	pass("2027-03-02")
	r.want("while the switch is off", "Ebook wanted | Audiobook not_out_yet", slotStates, id)
	t.Setenv("HOLYARRS_FLAGS", "books")
	pass("2027-03-02")
	r.want("on the day", "Ebook wanted | Audiobook wanted", slotStates, id)

	later := lantern()
	later.Editions[2].Published, later.Editions[3].Published = "2027-05-01", ""
	r.shelf["bk-lantern"] = later
	if out := r.refresh(id); len(out.Closed) != 1 || len(out.Opened) != 0 {
		t.Errorf("moved later: %+v", out)
	}
	r.want("moved later", "Ebook wanted | Audiobook not_out_yet", slotStates, id)
	later.Editions[2].Published = ""
	r.refresh(id)
	r.want("no day known", "Ebook wanted | Audiobook wanted", slotStates, id)

	later.Editions[2].Published = "2028-01-01"
	r.refresh(id)
	gate, wait := GateAnnounced, 10
	if _, err := r.Edit(r.ctx, id, TitleChange{ReleaseGate: &gate}, false, domain.System); err != nil {
		t.Fatal(err)
	}
	r.want("any time", "Ebook wanted | Audiobook wanted", slotStates, id)
	gate, r.clock = GateReleased, *d("2026-10-05")
	if _, err := r.Edit(r.ctx, id, TitleChange{ReleaseGate: &gate, GateDelayDays: &wait}, false, domain.System); err != nil {
		t.Fatal(err)
	}
	r.want("ten days later", "Ebook not_out_yet | Audiobook not_out_yet", slotStates, id)
	gate = GateInCinemas
	if _, err := r.Edit(r.ctx, id, TitleChange{ReleaseGate: &gate}, false, domain.System); !errors.Is(err, ErrBadBookGate) {
		t.Errorf("in cinemas: %v", err)
	}
}

// Nothing goes on a list the server calls incomplete. On a whole one a picked
// edition stays, marked, and comes back when it is listed again.
func TestRefreshKeepsPickedEditions(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", BookAddOptions{Forms: []BookForm{{Format: "ebook"}, {Format: "audiobook", EditionID: "ed-c"}}})
	all := r.list(editionIDs, id)
	short := lantern()
	short.Editions, short.EditionsComplete, short.Authors = short.Editions[:1], false, nil
	r.shelf["bk-lantern"] = short
	r.refresh(id)
	r.want("after a part of the list", all, editionIDs, id)
	r.want("after a part of the list", "Ebook any | Audiobook holyarrs:ed-c", picks, id)
	r.want("the authors nobody named", "2", "SELECT count(*) FROM book_author_titles WHERE title_id = ?", id)

	short.EditionsComplete = true
	r.shelf["bk-lantern"] = short
	r.refresh(id)
	r.want("after the whole list", "holyarrs:ed-c | holyarrs:ed-e", editionIDs, id)
	r.want("after the whole list", "Ebook any | Audiobook holyarrs:ed-c dropped", picks, id)
	r.shelf["bk-lantern"] = lantern()
	r.refresh(id)
	r.want("listed again", "Ebook any | Audiobook holyarrs:ed-c", picks, id)

	renamed := lantern()
	renamed.Editions[3].ID = "ed-c2"
	r.shelf["bk-lantern"] = renamed
	r.refresh(id)
	r.want("the same one under another id", "Ebook any | Audiobook holyarrs:ed-c2", picks, id)

	delete(r.shelf, "bk-lantern")
	if out := r.refresh(id); !out.Dropped {
		t.Errorf("gone at the server: %+v", out)
	}
	r.want("gone at the server", "active 1", "SELECT state || ' ' || (dropped_at IS NOT NULL) FROM titles WHERE id = ?", id)
}

// A preferred edition that an incomplete list leaves out stays, but the one
// the server prefers now takes its place, and with it the day of the form.
func TestRefreshMovesPreferredEdition(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", both())
	part := lantern()
	part.Editions = []metadata.BookEdition{{ID: "ed-e2", Format: "ebook", Title: "The Salt Lantern", Language: "fr", Published: "2027-01-05"}}
	part.PreferredEbook, part.EditionsComplete = "ed-e2", false
	r.shelf["bk-lantern"] = part
	r.refresh(id)
	r.want("the preferred ones", "holyarrs:ed-a | holyarrs:ed-e2", "SELECT source_id FROM book_editions WHERE title_id = ? AND preferred = 1 ORDER BY source_id", id)
}

// The timed refresh asks for new books and ones with a form still to come,
// and does nothing while the switch is off.
func TestRefreshBooksPlan(t *testing.T) {
	r := books(t)
	r.shelf["bk-old"] = metadata.Book{ID: "bk-old", Title: "Old Book", FirstPublished: "1990", Editions: []metadata.BookEdition{}}
	waits, old := r.add("holyarrs:bk-lantern", both()), r.add("holyarrs:bk-old", both())
	plan := func(byHand bool) []int64 {
		t.Helper()
		ids, _, err := r.bookRefreshPlan(r.ctx, byHand)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(ids)
		return ids
	}
	if got := plan(false); !slices.Equal(got, []int64{waits, old}) {
		t.Errorf("never fetched: %v", got)
	}
	r.refresh(waits)
	r.refresh(old)
	if got := plan(false); len(got) != 0 {
		t.Errorf("just fetched: %v", got)
	}
	if got := plan(true); len(got) != 2 {
		t.Errorf("by hand: %v", got)
	}
	r.clock = now.Add(13 * time.Hour)
	if got := plan(false); !slices.Equal(got, []int64{waits}) {
		t.Errorf("half a day later: %v", got)
	}
	t.Setenv("HOLYARRS_FLAGS", "")
	before := r.list("SELECT refreshed_at FROM titles ORDER BY id")
	if err := r.handleRefreshBooks(r.ctx, &jobs.Run{Job: domain.Job{Params: map[string]any{"by_hand": true}}}); err != nil {
		t.Fatal(err)
	}
	r.want("switched off", before, "SELECT refreshed_at FROM titles ORDER BY id")
}

// Another match takes the new book's details and keeps the copies. The
// picked narration follows by its ASIN.
func TestChangeBookMatch(t *testing.T) {
	t.Run("complete list", func(t *testing.T) { changeBookMatch(t, true) })
	t.Run("incomplete list", func(t *testing.T) { changeBookMatch(t, false) })
}

func changeBookMatch(t *testing.T, complete bool) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", BookAddOptions{Forms: []BookForm{{Format: "ebook"}, {Format: "audiobook", EditionID: "ed-a"}, {Format: "audiobook", EditionID: "ed-c"}}})
	r.shelf["bk-two"] = metadata.Book{ID: "bk-two", Title: "Lantern Two", FirstPublished: "2001", EditionsComplete: complete,
		Authors:  []metadata.BookAuthorName{{ID: "au-9", Name: "Ed Writer"}},
		Editions: []metadata.BookEdition{{ID: "two-a", Format: "audiobook", Title: "Lantern Two", Published: "2002", ASINs: []string{"B0FAKE0002"}}}}
	if err := r.ChangeMatch(r.ctx, id, "holyarrs:bk-lantern", domain.System); !errors.Is(err, ErrSameMatch) {
		t.Errorf("the same book: %v", err)
	}
	if err := r.ChangeMatch(r.ctx, id, "holyarrs:bk-two", domain.System); err != nil {
		t.Fatal(err)
	}
	r.want("the title", `Lantern Two 2001 {"asin":"B0FAKE0002","holyarrs":"bk-two"}`, "SELECT name || ' ' || year || ' ' || source_ids FROM titles WHERE id = ?", id)
	r.want("the picks", "Ebook any | Audiobook holyarrs:two-a | Audiobook 2 holyarrs:ed-c dropped", picks, id)
	r.want("the author", "Ed Writer", "SELECT a.name FROM book_authors a JOIN book_author_titles l ON l.author_id = a.id WHERE l.title_id = ?", id)
	r.want("the series", "", "SELECT position FROM book_series_titles WHERE title_id = ?", id)
	r.want("the slots", "Ebook wanted | Audiobook wanted | Audiobook 2 not_out_yet", slotStates, id)
	other := r.add("holyarrs:bk-lantern", both())
	r.want("a folder of its own", "Mara Ellwood/The Salt Lantern (2026) [bk-lantern] | Mara Ellwood/The Salt Lantern (2026) [bk-lantern] [Audiobook]",
		"SELECT folder_name FROM versions WHERE title_id = ? ORDER BY id", other)
	var there *BookAlreadyAddedError
	if err := r.ChangeMatch(r.ctx, id, "holyarrs:bk-lantern", domain.System); !errors.As(err, &there) || there.TitleID != other {
		t.Errorf("a book that is there: %v", err)
	}
}

// Deleting one form leaves the other and its files. Deleting the book takes
// both to the holding folder, and it can be added again.
func TestDeleteBookForms(t *testing.T) {
	r := books(t)
	id := r.add("holyarrs:bk-lantern", both())
	vs, err := database.Select[mediafiles.Version](r.ctx, r.Store.Read(), "versions", "title_id = ? ORDER BY id", id)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, v := range vs {
		rel := v.FolderName + "/book." + map[string]string{"ebook": "epub", "audiobook": "m4b"}[v.BookFormat]
		files[v.BookFormat] = filepath.Join(r.root, rel)
		if err := os.MkdirAll(filepath.Dir(files[v.BookFormat]), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(files[v.BookFormat], []byte("made up"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := r.Store.Write(r.ctx, func(tx *sql.Tx) error {
			f := &mediafiles.File{VersionID: v.ID, RelativePath: rel, Size: 7, AddedAt: now, Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "copy", Role: "main", State: "present"}
			if err := tx.QueryRow("SELECT id FROM slots WHERE version_id = ?", v.ID).Scan(&v.ID); err != nil {
				return err
			}
			f.SlotIDs = []int64{v.ID}
			fid, err := database.Insert(tx, "files", f, domain.System)
			if err != nil {
				return err
			}
			_, err = tx.Exec("UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?", fid, v.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	there := func(format string) bool { _, err := os.Stat(files[format]); return err == nil }
	if p, err := r.StopVersion(r.ctx, id, vs[1].ID, RemoveChoice{DeleteFiles: true}, true, domain.System); err != nil || len(p.Held) != 1 {
		t.Fatalf("delete the audiobook: %+v %v", p, err)
	}
	if there("audiobook") || !there("ebook") {
		t.Errorf("audiobook there %v, ebook there %v", there("audiobook"), there("ebook"))
	}
	r.want("the ebook", "Ebook in_library", slotStates+" LIMIT 1", id)
	p, err := r.Remove(r.ctx, id, RemoveChoice{DeleteFiles: true, NeverAdd: true}, true, domain.System)
	if err != nil || len(p.Held) != 1 || p.Choice.NeverAdd {
		t.Fatalf("delete the book: %+v %v", p, err)
	}
	if there("ebook") {
		t.Error("the ebook is still there")
	}
	r.want("the slots", "Ebook removed | Audiobook removed", slotStates, id)
	if again := r.add("holyarrs:bk-lantern", both()); again == id {
		t.Error("the deleted Title came back as it was")
	}
}
