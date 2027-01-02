package mediafiles

import (
	"database/sql"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// A book with two authors, two series and two narrations beside its ebook is
// stored and read back whole, and so is a book known only from its files.
func TestBookRecordsAreKept(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx := t.Context()
	write := func(fn func(tx *sql.Tx) error) {
		t.Helper()
		if err := s.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	p := func(v string) *string { return &v }
	out, half, length, month := time.Date(2020, 3, 31, 0, 0, 0, 0, time.UTC), 1.5, 45_000_000, "month"
	yes, no := true, false

	folder := &LibraryFolder{Path: "/books", Kind: "book", Label: "Books", Health: "ok"}
	book := &Title{Kind: "book", Name: "Good Book", SortName: "Good Book", MetadataSource: "book-source", NewPartsPolicy: "all",
		ReleaseGate: "released", GateDriver: "announced", WhyAdded: "author_follow", Status: "released", State: "active"}
	files := &Title{Kind: "book", Name: "Files Only", SortName: "Files Only", MetadataSource: "local", NewPartsPolicy: "all",
		ReleaseGate: "released", GateDriver: "announced", WhyAdded: "import", Status: "released", State: "active"}
	editions := []*BookEdition{
		{Format: "ebook", SourceID: p("book-source:e1"), Name: "Good Book", Language: "en", ISBNs: []string{"9780000000001", "0000000001"}, ASINs: []string{}, Narrators: []string{}},
		{Format: "audiobook", SourceID: p("book-source:a1"), Name: "Good Book", Language: "en", ReleaseDate: &out, ReleaseDatePrecision: &month,
			ISBNs: []string{}, ASINs: []string{"B000000001", "B000000002"}, Narrators: []string{"Ann Reader", "Bo Reader"}, Abridged: &no, Production: "full_cast", LengthMS: &length},
		{Format: "audiobook", SourceID: p("book-source:a2"), Name: "Good Book", ISBNs: []string{}, ASINs: []string{}, Narrators: []string{"Cy Reader"}, Abridged: &yes, DroppedAt: &out},
	}
	unmatched := []*BookEdition{
		{Format: "ebook", Name: "Files Only", ISBNs: []string{}, ASINs: []string{}, Narrators: []string{}},
		{Format: "audiobook", Name: "Files Only", ISBNs: []string{}, ASINs: []string{}, Narrators: []string{}},
	}
	authors := []*BookAuthor{{SourceID: p("book-source:1"), Name: "Dee Writer", SortName: "Writer, Dee"}, {Name: "Ed Writer", SortName: "Writer, Ed"},
		{Name: "Ed Writer", SortName: "Writer, Ed"}}
	series := []*BookSeries{{SourceID: p("book-source:1"), Name: "First Series"}, {Name: "Second Series"}, {Name: "Third Series"}}
	versions := []*Version{{Label: "Ebook", IsMain: true, BookFormat: "ebook"}, {Label: "Audiobook", BookFormat: "audiobook"}, {Label: "Audiobook 2", BookFormat: "audiobook"}}
	var byAuthor []BookAuthorTitle
	var inSeries []BookSeriesTitle
	write(func(tx *sql.Tx) error {
		add := func(table string, v any) int64 {
			t.Helper()
			id, err := database.Insert(tx, table, v, database.System)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		add("library_folders", folder)
		add("titles", book)
		add("titles", files)
		add("items", &Item{TitleID: book.ID, Kind: "book"})
		for _, e := range editions {
			e.TitleID = book.ID
			add("book_editions", e)
		}
		for _, e := range unmatched {
			e.TitleID = files.ID
			add("book_editions", e)
		}
		for _, a := range authors {
			add("book_authors", a)
		}
		for _, r := range series {
			add("book_series", r)
		}
		byAuthor = []BookAuthorTitle{{AuthorID: authors[1].ID, TitleID: book.ID, Position: 1}, {AuthorID: authors[0].ID, TitleID: book.ID, Position: 2}}
		for i := range byAuthor {
			add("book_author_titles", &byAuthor[i])
		}
		inSeries = []BookSeriesTitle{{SeriesID: series[0].ID, TitleID: book.ID, Position: "1.5", SortPosition: &half, IsMain: true},
			{SeriesID: series[1].ID, TitleID: book.ID, Position: "extra"}}
		for i := range inSeries {
			add("book_series_titles", &inSeries[i])
		}
		var rules int64
		if err := tx.QueryRow("SELECT min(id) FROM pick_rules").Scan(&rules); err != nil {
			return err
		}
		for i, v := range versions {
			v.TitleID, v.PickRulesID, v.LibraryFolderID, v.AudioLanguages, v.BookEditionID = book.ID, rules, folder.ID, []string{}, &editions[i].ID
			add("versions", v)
		}
		return nil
	})

	sameBooks(t, s, "book_editions", "1 ORDER BY id", append(deref(editions), deref(unmatched)...))
	sameBooks(t, s, "book_authors", "1 ORDER BY id", deref(authors))
	sameBooks(t, s, "book_series", "1 ORDER BY id", deref(series))
	sameBooks(t, s, "versions", "1 ORDER BY id", deref(versions))
	sameBooks(t, s, "book_author_titles", "1 ORDER BY position", byAuthor)
	sameBooks(t, s, "book_series_titles", "1 ORDER BY series_id", inSeries)

	for name, bad := range map[string]struct {
		table string
		row   any
		want  string
	}{
		"an edition twice":       {"book_editions", &BookEdition{TitleID: book.ID, Format: "ebook", SourceID: p("book-source:e1")}, "UNIQUE"},
		"a printed edition":      {"book_editions", &BookEdition{TitleID: book.ID, Format: "print"}, "CHECK"},
		"an odd production":      {"book_editions", &BookEdition{TitleID: book.ID, Format: "audiobook", Production: "Full Cast"}, "CHECK"},
		"an author twice":        {"book_authors", &BookAuthor{SourceID: p("book-source:1")}, "UNIQUE"},
		"a second main series":   {"book_series_titles", &BookSeriesTitle{SeriesID: series[2].ID, TitleID: book.ID, IsMain: true}, "UNIQUE"},
		"an unknown book format": {"versions", &Version{TitleID: files.ID, PickRulesID: versions[0].PickRulesID, LibraryFolderID: folder.ID, BookFormat: "print"}, "CHECK"},
	} {
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := database.Insert(tx, bad.table, bad.row, database.System); return err })
		if err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%s: want a %s refusal, got %v", name, bad.want, err)
		}
	}

	// A removed edition leaves the Version, and a removed book leaves its
	// authors and series.
	write(func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM book_editions WHERE id = ?", editions[2].ID)
		return err
	})
	versions[2].BookEditionID = nil
	sameBooks(t, s, "versions", "1 ORDER BY id", deref(versions))
	write(func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM titles WHERE id = ?", book.ID); return err })
	sameBooks(t, s, "book_editions", "1 ORDER BY id", deref(unmatched))
	sameBooks(t, s, "book_author_titles", "", []BookAuthorTitle(nil))
	sameBooks(t, s, "book_series_titles", "", []BookSeriesTitle(nil))
	sameBooks(t, s, "book_authors", "1 ORDER BY id", deref(authors))
	sameBooks(t, s, "book_series", "1 ORDER BY id", deref(series))
}

func deref[T any](in []*T) (out []T) {
	for _, v := range in {
		out = append(out, *v)
	}
	return out
}

func sameBooks[T any](t *testing.T, s *database.Store, table, where string, want []T) {
	t.Helper()
	got, err := database.Select[T](t.Context(), s.Read(), table, where)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\ngot  %+v\nwant %+v", table, got, want)
	}
}
