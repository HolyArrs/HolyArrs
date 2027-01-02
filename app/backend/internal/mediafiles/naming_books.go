package mediafiles

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Default book patterns: Author/Title (Year)/Author - Title for single files,
// and Title - Part 01 for each file of a multipart audiobook.
const (
	DefaultBookAuthorFolderPattern = "{author}"
	DefaultBookSeriesFolderPattern = "{bookseries}"
	DefaultBookFolderPattern       = "{book_title} ({year})"
	DefaultBookFilePattern         = "{author} - {book_title}"
	DefaultBookPartPattern         = "{book_title} - Part {part}"
)

// Byte caps per book path component so Author/BookSeries/BookFolder fits
// inside a Version's 200-byte folder limit even with a copy label appended.
const (
	BookMaxAuthor = 60
	BookMaxSeries = 50
	BookMaxFolder = 80
	BookMaxFile   = 200
)

// bookWords may appear only in book patterns ({year}, {edition} and {format}
// are shared with other kinds).
var bookWords = map[string]bool{
	"author": true, "author_sort": true, "book_title": true, "book_sort_title": true,
	"bookseries": true, "bookseries_number": true, "narrator": true, "part": true, "part_total": true,
}

func init() {
	for k, v := range map[string]string{
		"author":            "the first author's name",
		"author_sort":       "the first author's sort name, last name first (Ellwood, Mara)",
		"book_title":        "the book title",
		"book_sort_title":   "the book title with a leading The, A or An moved to the end",
		"bookseries":        "the main book series name; empty when the book is not in one",
		"bookseries_number": "the book's place in its main book series, such as 2 or 1.5; empty when unknown",
		"narrator":          "the audiobook's narrator; empty for an ebook or when unknown",
		"part":              "the part number of a multipart audiobook, padded to at least two digits (01 to 80)",
		"part_total":        "how many parts the audiobook has",
	} {
		Words[k] = v
	}
}

// NamingWords lists the naming words shown in Settings. While books are off,
// book-only words are left out.
func NamingWords(booksOn bool) map[string]string {
	out := make(map[string]string, len(Words))
	for k, v := range Words {
		if !booksOn && bookWords[k] {
			continue
		}
		out[k] = v
	}
	return out
}

// BookFacts are what a book's folders and file names are made from.
type BookFacts struct {
	Author       string
	AuthorSort   string
	Title        string
	Series       string
	SeriesNumber string
	Year         int
	Narrator     string
	Edition      string
	Part         int
	Parts        int
	Ext          string // with the dot
}

func (s *NamingSettings) fillBooks() {
	for _, f := range []struct {
		p   *string
		def string
	}{
		{&s.BookAuthorFolderPattern, DefaultBookAuthorFolderPattern},
		{&s.BookSeriesFolderPattern, DefaultBookSeriesFolderPattern},
		{&s.BookFolderPattern, DefaultBookFolderPattern},
		{&s.BookFilePattern, DefaultBookFilePattern},
		{&s.BookPartPattern, DefaultBookPartPattern},
	} {
		if strings.TrimSpace(*f.p) == "" {
			*f.p = f.def
		}
	}
}

// validateBooks says what is wrong with the book patterns.
func (s NamingSettings) validateBooks() error {
	for _, p := range []struct{ name, pat, need, alt string }{
		{"book author folder pattern", s.BookAuthorFolderPattern, "author", "author_sort"},
		{"book series folder pattern", s.BookSeriesFolderPattern, "bookseries", ""},
		{"book folder pattern", s.BookFolderPattern, "book_title", "book_sort_title"},
		{"book file pattern", s.BookFilePattern, "book_title", "book_sort_title"},
		{"book part pattern", s.BookPartPattern, "part", ""},
	} {
		if strings.TrimSpace(p.pat) == "" {
			return fmt.Errorf("the %s is empty", p.name)
		}
		if len(p.pat) > MaxPattern {
			return fmt.Errorf("the %s is too long (%d characters at most)", p.name, MaxPattern)
		}
		if strings.ContainsAny(p.pat, `/\`) {
			return fmt.Errorf("the %s holds a folder separator; it names one folder or one file", p.name)
		}
		words, err := wordsOf(p.pat)
		if err != nil {
			return fmt.Errorf("the %s: %w", p.name, err)
		}
		for w := range words {
			if !bookWords[w] && w != "year" && w != "edition" && w != "format" {
				return fmt.Errorf("the %s cannot use {%s}; book patterns use book words such as {author}, {book_title} and {part}", p.name, w)
			}
		}
		if !words[p.need] && (p.alt == "" || !words[p.alt]) {
			if p.alt != "" {
				return fmt.Errorf("the %s must hold {%s} or {%s}", p.name, p.need, p.alt)
			}
			return fmt.Errorf("the %s must hold {%s}", p.name, p.need)
		}
	}
	return nil
}

func bookAuthorSort(name string) string {
	name = strings.TrimSpace(name)
	at := strings.LastIndex(name, " ")
	if at < 0 {
		return name
	}
	return name[at+1:] + ", " + name[:at]
}

func bookVals(f BookFacts) map[string]string {
	year := ""
	if f.Year > 0 {
		year = strconv.Itoa(f.Year)
	}
	sortAuthor := strings.TrimSpace(f.AuthorSort)
	if sortAuthor == "" {
		sortAuthor = bookAuthorSort(f.Author)
	}
	width := 2
	if f.Parts >= 100 {
		width = len(strconv.Itoa(f.Parts))
	}
	part, total := "", ""
	if f.Part > 0 {
		part = fmt.Sprintf("%0*d", width, f.Part)
	}
	if f.Parts > 0 {
		total = strconv.Itoa(f.Parts)
	}
	return map[string]string{
		"author":            f.Author,
		"author_sort":       sortAuthor,
		"book_title":        f.Title,
		"book_sort_title":   sortTitle(f.Title),
		"bookseries":        f.Series,
		"bookseries_number": f.SeriesNumber,
		"year":              year,
		"narrator":          f.Narrator,
		"edition":           f.Edition,
		"part":              part,
		"part_total":        total,
		"format":            strings.ToUpper(strings.TrimPrefix(f.Ext, ".")),
	}
}

// BookAuthorFolder names an author folder from the book author folder pattern.
func BookAuthorFolder(s NamingSettings, f BookFacts) string {
	s.fillBooks()
	s = s.For(PartBooks)
	if clean(s, f.Author) == "" {
		f.Author, f.AuthorSort = "Unknown author", "Unknown author"
	}
	vals := bookVals(f)
	key := "author"
	if UsesWord(s.BookAuthorFolderPattern, "author_sort") {
		key = "author_sort"
	}
	name := fit(s, s.BookAuthorFolderPattern, vals, key, BookMaxAuthor)
	if name == "" {
		return "Unknown author"
	}
	return name
}

// BookSeriesFolder names the series subfolder under the author folder; empty
// when book series folders are off or the book is not in a series.
func BookSeriesFolder(s NamingSettings, f BookFacts) string {
	s.fillBooks()
	s = s.For(PartBooks)
	if !s.BookSeriesFolders || clean(s, f.Series) == "" {
		return ""
	}
	return fit(s, s.BookSeriesFolderPattern, bookVals(f), "bookseries", BookMaxSeries)
}

// BookFolder names a book's own folder from the book folder pattern.
func BookFolder(s NamingSettings, f BookFacts) string {
	s.fillBooks()
	s = s.For(PartBooks)
	if clean(s, f.Title) == "" {
		f.Title = "Unknown book"
	}
	vals := bookVals(f)
	key := "book_title"
	if UsesWord(s.BookFolderPattern, "book_sort_title") {
		key = "book_sort_title"
	}
	name := fit(s, s.BookFolderPattern, vals, key, BookMaxFolder)
	if name == "" {
		return "Unknown book"
	}
	return name
}

// BookFolderPath is the book's folder inside its Library folder, with forward
// slashes: author folder, optional series folder, and book folder.
func BookFolderPath(s NamingSettings, f BookFacts) string {
	return path.Join(BookAuthorFolder(s, f), BookSeriesFolder(s, f), BookFolder(s, f))
}

// BookFile names a book file (with its extension): the part pattern for a
// multipart audiobook (2+ files), and the book file pattern otherwise.
func BookFile(s NamingSettings, f BookFacts) string {
	s.fillBooks()
	s = s.For(PartBooks)
	pat := s.BookFilePattern
	if f.Parts > 1 && f.Part > 0 {
		pat = s.BookPartPattern
	}
	ext := strings.ToLower(f.Ext)
	vals := bookVals(f)
	key := "book_title"
	if UsesWord(pat, "book_sort_title") {
		key = "book_sort_title"
	}
	name := fit(s, pat, vals, key, BookMaxFile-len(ext))
	if name == "" {
		name = "Unnamed"
	}
	return name + ext
}

// BookPath is where a book file goes inside its Library folder, with forward
// slashes. Imports and renames both use it, so a rename preview matches what a
// rename does.
func BookPath(s NamingSettings, f BookFacts) string {
	return path.Join(BookFolderPath(s, f), BookFile(s, f))
}

// BookFactsFor fills BookFacts for one book Version and file from the Title,
// Version and BookNamingMeta. Both importing and renaming call it so they
// always produce the same narrators, edition name and file paths.
func BookFactsFor(t Title, year int, v Version, meta BookNamingMeta, ext string, part, parts int) BookFacts {
	bf := BookFacts{
		Author:       meta.Author,
		AuthorSort:   meta.AuthorSort,
		Title:        t.Name,
		Series:       meta.Series,
		SeriesNumber: meta.SeriesNumber,
		Year:         year,
		Part:         part,
		Parts:        parts,
		Ext:          ext,
	}
	if ed, ok := ShownBookEdition(v, meta.Editions); ok {
		if v.BookFormat == BookAudiobook && len(ed.Narrators) > 0 {
			bf.Narrator = strings.Join(ed.Narrators, ", ")
		}
		if v.BookEditionID != nil && ed.Name != "" && !strings.EqualFold(strings.TrimSpace(ed.Name), strings.TrimSpace(t.Name)) {
			bf.Edition = ed.Name
		}
	}
	return bf
}

// BookVersionFolders resolves the destination folder (relative to the Library
// folder) for each Version of a book Title. Two Versions of the same book form
// whose naming pattern produces the same folder keep the second Version's label
// in brackets so importing a second narration never collides with the first and
// renaming right after an import has nothing to move.
func BookVersionFolders(ns NamingSettings, t Title, year int, versions []Version, meta BookNamingMeta) map[int64]string {
	ordered := slices.Clone(versions)
	slices.SortFunc(ordered, func(a, b Version) int {
		if a.IsMain != b.IsMain {
			if a.IsMain {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.ID, b.ID)
	})
	out := make(map[int64]string, len(ordered))
	seenSameFormat := map[[2]string]int64{} // [book_format, lower(folder)] -> first version id
	for _, v := range ordered {
		bf := BookFactsFor(t, year, v, meta, "", 0, 1)
		folder := BookFolderPath(ns, bf)
		key := [2]string{v.BookFormat, strings.ToLower(folder)}
		if other, exists := seenSameFormat[key]; exists && other != v.ID {
			lbl := strings.TrimSpace(v.Label)
			if lbl == "" {
				lbl = fmt.Sprintf("Copy %d", v.ID)
			}
			if cand := folder + " [" + CleanWith(ns.For(PartBooks), lbl) + "]"; len(cand) <= 200 {
				folder = cand
			}
		}
		seenSameFormat[[2]string{v.BookFormat, strings.ToLower(folder)}] = v.ID
		out[v.ID] = folder
	}
	return out
}
