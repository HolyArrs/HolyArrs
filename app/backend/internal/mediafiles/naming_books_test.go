package mediafiles

import (
	"strings"
	"testing"
)

func TestBookNamingDefaults(t *testing.T) {
	ns := NamingDefaults()
	ebook := BookFacts{
		Author: "Mara Ellwood", Title: "The Salt Lantern", Year: 2015,
		Series: "The Tidewater Lamps", SeriesNumber: "1", Ext: ".epub",
	}
	if got, want := BookPath(ns, ebook), "Mara Ellwood/The Salt Lantern (2015)/Mara Ellwood - The Salt Lantern.epub"; got != want {
		t.Fatalf("ebook default = %q, want %q", got, want)
	}

	part := BookFacts{
		Author: "Mara Ellwood", Title: "The Drowned Observatory", Year: 2018,
		Series: "The Tidewater Lamps", SeriesNumber: "2", Narrator: "Imogen Vale",
		Part: 7, Parts: 80, Ext: ".mp3",
	}
	if got, want := BookPath(ns, part), "Mara Ellwood/The Drowned Observatory (2018)/The Drowned Observatory - Part 07.mp3"; got != want {
		t.Fatalf("part default = %q, want %q", got, want)
	}
	part.Part = 80
	if got, want := BookFile(ns, part), "The Drowned Observatory - Part 80.mp3"; got != want {
		t.Fatalf("part 80 = %q, want %q", got, want)
	}
}

func TestBookNamingSeriesFoldersAndCustomPatterns(t *testing.T) {
	ns := NamingDefaults()
	ns.BookAuthorFolderPattern = "{author_sort}"
	ns.BookSeriesFolders = true
	ns.BookSeriesFolderPattern = "{bookseries}"
	ns.BookFolderPattern = "{bookseries_number} - {book_title}"
	ns.BookPartPattern = "{part} - {book_title} ({narrator})"
	if err := ns.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	inSeries := BookFacts{
		Author: "Mara Ellwood", Title: "The Drowned Observatory", Year: 2018,
		Series: "The Tidewater Lamps", SeriesNumber: "2", Narrator: "Imogen Vale",
		Part: 1, Parts: 80, Ext: ".mp3",
	}
	want := "Ellwood, Mara/The Tidewater Lamps/2 - The Drowned Observatory/01 - The Drowned Observatory (Imogen Vale).mp3"
	if got := BookPath(ns, inSeries); got != want {
		t.Fatalf("in series = %q, want %q", got, want)
	}
	// Standalone book skips the empty series folder and trims the empty number.
	standalone := BookFacts{Author: "Mara Ellwood", Title: "Harbour Notes", Year: 2020, Ext: ".epub"}
	wantAlone := "Ellwood, Mara/Harbour Notes/Mara Ellwood - Harbour Notes.epub"
	if got := BookPath(ns, standalone); got != wantAlone {
		t.Fatalf("standalone = %q, want %q", got, wantAlone)
	}
	// Over 99 parts pads to three digits so part order stays lexical.
	many := inSeries
	many.Parts, many.Part = 120, 5
	if got := BookFile(ns, many); got != "005 - The Drowned Observatory (Imogen Vale).mp3" {
		t.Fatalf("120 parts = %q", got)
	}
}

func TestBookNamingUnsafeAndLongNames(t *testing.T) {
	ns := NamingDefaults()
	f := BookFacts{
		Author: "作者 / 测试",
		Title:  "What: Where / Why? " + strings.Repeat("الكتاب ", 30),
		Year:   2024,
		Ext:    ".epub",
	}
	p := BookPath(ns, f)
	if strings.ContainsAny(p, `:*?"<>|\`) {
		t.Fatalf("unsafe characters left in %q", p)
	}
	parts := strings.Split(p, "/")
	if len(parts) != 3 {
		t.Fatalf("expected 3 segments (author/book/file), got %d: %q", len(parts), p)
	}
	if len(parts[0]) > BookMaxAuthor || len(parts[1]) > BookMaxFolder || len(parts[2]) > BookMaxFile {
		t.Fatalf("segment too long: %d / %d / %d", len(parts[0]), len(parts[1]), len(parts[2]))
	}
	if folder := BookFolderPath(ns, f); len(folder) > 200 {
		t.Fatalf("folder too long for Version: %d bytes", len(folder))
	}
}

func TestBookNamingValidation(t *testing.T) {
	cases := []func(*NamingSettings){
		func(s *NamingSettings) { s.BookAuthorFolderPattern = "{book_title}" },
		func(s *NamingSettings) { s.BookSeriesFolderPattern = "{book_title}" },
		func(s *NamingSettings) { s.BookFolderPattern = "{author}" },
		func(s *NamingSettings) { s.BookFilePattern = "{author}" },
		func(s *NamingSettings) { s.BookPartPattern = "{book_title}" },
		func(s *NamingSettings) { s.BookFolderPattern = "{book_title}/{year}" },
		func(s *NamingSettings) { s.BookFilePattern = "{book_title} {season}" },
		func(s *NamingSettings) { s.FilePattern = "{title} {narrator}" },
		func(s *NamingSettings) { s.TrackPattern = "{track} - {book_title}" },
	}
	for i, mutate := range cases {
		ns := NamingDefaults()
		mutate(&ns)
		if err := ns.Validate(); err == nil {
			t.Errorf("case %d: expected validation error", i)
		}
	}
	if got := NamingWords(false); got["narrator"] != "" || got["book_title"] != "" {
		t.Errorf("books off exposed book words: %v", got)
	}
	if got := NamingWords(true); got["narrator"] == "" || got["book_title"] == "" {
		t.Errorf("books on missing book words")
	}
}
