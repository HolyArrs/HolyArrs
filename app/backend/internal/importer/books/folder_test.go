package books

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
)

func readFiles(t *testing.T, files []bookfiles.File) Folder {
	t.Helper()
	dir := t.TempDir()
	if err := bookfiles.Write(dir, files); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFolder(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// shape writes a folder down in short: each book's forms with the number of
// parts and the doubts, then its extras.
func shape(f Folder) string {
	var out []string
	for _, b := range f.Books {
		s := b.Folder + ":"
		for _, x := range b.Forms {
			s += fmt.Sprintf(" %s×%d", x.Type, len(x.Parts))
			for _, d := range x.Doubts {
				s += "!" + string(d.Kind)
			}
		}
		for _, e := range b.Extras {
			s += " +" + e.Kind
		}
		out = append(out, s)
	}
	for _, e := range f.Extras {
		out = append(out, "+"+e.Path)
	}
	return strings.Join(out, "\n")
}

func TestSetsAsBooks(t *testing.T) {
	for name, want := range map[string]string{
		"both-forms":      "Mara Ellwood/The Salt Lantern: m4b×1 epub×1 mobi×1 +picture",
		"eighty-parts":    "Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory: mp3×80 +cue +note +picture",
		"same-names":      "The Salt Lantern: mp3×6",
		"parts-and-discs": "The Salt Lantern: mp3×8",
		"order-differs":   "The Salt Lantern: mp3×4!order_differs",
		"all-track-01":    "The Salt Lantern: mp3×12",
		"part-missing":    "The Salt Lantern: mp3×4!part_missing",
		"no-tags":         "The Salt Lantern: mp3×3",
		"nested-audio":    "The Salt Lantern: mp3×3 epub×1",
		"companion-pdf":   "The Salt Lantern: m4b×1 +pdf",
		"several-books":   "Mara Ellwood: mp3×3\nMara Ellwood: mp3×1\nMara Ellwood: azw3×1 epub×1 +picture",
		"two-narrators":   "The Salt Lantern: m4b×1 m4b×1",
		"trilogy":         ": m4b×1!several_books",
		"collection":      ": m4b×1",
		"odd-files":       "abridged: mp3×1\nchanging: mp3×1\npacked: pdf×1\nxhe: m4b×1",
		"shelf": "Mara Ellwood/The Drowned Observatory: mp3×12\nMara Ellwood/The Ferryman's Ledger: epub×1\nMara Ellwood/The Salt Lantern: mp3×38 epub×1\n" +
			"The Lighthouse Keeper of the Night Market: epub×1\nTobias Renn/Cartographers of the Quiet Sea: epub×1\nTobias Renn/Night Trains, Short Nights: m4b×1",
		"unsure-parts": "Mara Ellwood/The Long Watch: mp3×5!order_differs!part_missing",
		"refused":      "",
	} {
		t.Run(name, func(t *testing.T) {
			if got := shape(readFiles(t, bookfiles.Set(name))); got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
	if len(bookfiles.Sets()) != 18 {
		t.Error("a set is not tested here")
	}
}

func TestRefusedReasons(t *testing.T) {
	f := readFiles(t, bookfiles.Set("refused"))
	if len(f.Refused) != 13 {
		t.Fatalf("%d refused", len(f.Refused))
	}
	for _, r := range f.Refused {
		want := map[string]Why{"locked": Locked, "cut": Damaged, "other": Damaged}[path.Dir(r.Path)]
		if r.Path == "other/page.epub" || r.Path == "other/tone.flac" {
			want = Unsupported
		}
		if r.Why != want || r.Detail == "" {
			t.Errorf("%s: %v", r.Path, r.Error())
		}
	}
	if i := slices.IndexFunc(f.Refused, func(r RefusedFile) bool { return r.Path == "locked/a.epub" }); len(f.Refused[i].Hints.Titles) == 0 {
		t.Error("a locked epub still says its title")
	}
}

// 80 parts play 1, 2, 3 ... 10, and their size and length are the sum of the files.
func TestEightyParts(t *testing.T) {
	form := readFiles(t, bookfiles.Set("eighty-parts")).Books[0].Forms[0]
	var size int64
	ms := 0
	for i, p := range form.Parts {
		if !strings.HasSuffix(p.Path, fmt.Sprintf(" - %d.mp3", i+1)) || p.Place.Track != i+1 {
			t.Fatalf("part %d is %s at %+v", i+1, p.Path, p.Place)
		}
		size, ms = size+p.Size, ms+p.LengthMS
	}
	if form.Size != size || form.LengthMS != ms || ms < 390_000 || form.Bitrate != bitrate(size, ms) {
		t.Errorf("size %d length %d bitrate %d", form.Size, form.LengthMS, form.Bitrate)
	}
	same(t, "the chapter names are no title", form.Hints.Titles, "The Drowned Observatory")
}

func TestSameNamesOnTwoDiscs(t *testing.T) {
	var got []string
	for _, p := range readFiles(t, bookfiles.Set("same-names")).Books[0].Forms[0].Parts {
		got = append(got, strings.TrimPrefix(p.Path, "The Salt Lantern/"))
	}
	want := []string{"CD1/Track 01.mp3", "CD1/Track 02.mp3", "CD1/Track 03.mp3", "CD2/Track 01.mp3", "CD2/Track 02.mp3", "CD2/Track 03.mp3"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// A part that cannot be read is missed, not passed over.
func TestDamagedPart(t *testing.T) {
	files := bookfiles.Set("same-names")
	files[4].Data = nil
	f := readFiles(t, files)
	if got, want := shape(f), "The Salt Lantern: mp3×5!part_missing!part_refused"; got != want || len(f.Refused) != 1 {
		t.Errorf("got %s, %d refused", got, len(f.Refused))
	}
}

func file(name string, b bookfiles.Book) bookfiles.File {
	return bookfiles.File{Path: name, Data: bookfiles.Make(path.Ext(name), b)}
}

func TestMoreFolders(t *testing.T) {
	book := bookfiles.SaltLanternAudio
	other := bookfiles.DrownedObservatoryAudio
	part := func(b bookfiles.Book, n int) bookfiles.Book {
		b.Album, b.Title, b.Track = b.Title, fmt.Sprintf("Chapter %d", n), n
		return b
	}
	bare := bookfiles.Book{}
	reader := func(b bookfiles.Book, who string) bookfiles.Book { b.Narrators = []string{who}; return b }
	named := func(b bookfiles.Book, album string) bookfiles.Book { b.Album = album; return b }
	long := func(b bookfiles.Book) bookfiles.Book {
		b.Seconds = 2 * 60 * 60
		b.Album = "The Tidewater Lamps"
		return b
	}
	ebook := bookfiles.SaltLantern
	called := func(title string) bookfiles.Book { return bookfiles.Book{Title: title} }
	hours := func(title, album string, track int) bookfiles.Book {
		return bookfiles.Book{Title: title, Album: album, Track: track, Seconds: 3 * 60 * 60}
	}
	volume := func(title, stem, ext string, b bookfiles.Book) bookfiles.File {
		b.Title, b.Album, b.Seconds = title, "Rivergate", cmp.Or(b.Seconds, 9*60*60)
		return file("x/"+stem+ext, b)
	}
	at := func(place string) bookfiles.Book { return bookfiles.Book{Series: "Rivergate", Place: place} }
	in := func(title, place string) bookfiles.Book {
		return bookfiles.Book{Title: title, Series: "Rivergate", Place: place, Authors: []string{"Ellwood, Mara"}}
	}
	for name, c := range map[string]struct {
		files []bookfiles.File
		want  string
	}{
		"volumes under a series album": {[]bookfiles.File{volume("Rivergate, Vol. 1", "Rivergate, Vol. 1", ".m4b", bare), volume("Rivergate, Vol. 2", "Rivergate, Vol. 2", ".m4b", bare)}, "x: m4b×1\nx: m4b×1"},
		"volumes, both track 1": {[]bookfiles.File{volume("Rivergate, Book 1", "a", ".mp3", bookfiles.Book{Track: 1}), volume("Rivergate, Book 2", "b", ".mp3", bookfiles.Book{Track: 1})},
			"x: mp3×1\nx: mp3×1"},
		"volumes in parts": {[]bookfiles.File{volume("Rivergate, Vol. 1, Part 1", "a", ".mp3", bare), volume("Rivergate, Vol. 1, Part 2", "b", ".mp3", bare),
			volume("Rivergate, Vol. 2, Part 1", "c", ".mp3", bare), volume("Rivergate, Vol. 2, Part 2", "d", ".mp3", bare)}, "x: mp3×2!order_unsure!several_books\nx: mp3×2!order_unsure!several_books"},
		"volumes without tags":     {[]bookfiles.File{file("x/Rivergate Vol 1.m4b", bookfiles.Book{Seconds: 9 * 60 * 60}), file("x/Rivergate Vol 2.m4b", bookfiles.Book{Seconds: 9 * 60 * 60})}, "x: m4b×1\nx: m4b×1"},
		"only called book 1 and 2": {[]bookfiles.File{volume("Book 1", "1", ".m4b", bookfiles.Book{Seconds: 3 * 60 * 60}), volume("Book 2", "2", ".m4b", bookfiles.Book{Seconds: 3 * 60 * 60})}, "x: m4b×2!several_books"},
		"only called 1 and 2":      {[]bookfiles.File{volume("1", "1", ".m4b", bare), volume("2", "2", ".m4b", bare)}, "x: m4b×2!several_books"},
		"places in the tags":       {[]bookfiles.File{volume("Rivergate", "1", ".m4b", at("1")), volume("Rivergate", "2", ".m4b", at("2"))}, "x: m4b×1\nx: m4b×1"},
		"places of short files": {[]bookfiles.File{volume("One", "1", ".mp3", bookfiles.Book{Series: "Rivergate", Place: "1", Seconds: 600}), volume("Two", "2", ".mp3", bookfiles.Book{Series: "Rivergate", Place: "2", Seconds: 600})},
			"x: mp3×2!several_books"},
		"two store ids": {[]bookfiles.File{volume("1", "1", ".m4b", bookfiles.Book{ASIN: "B0FAKE0001", Seconds: 3 * 60 * 60}), volume("2", "2", ".m4b", bookfiles.Book{ASIN: "B0FAKE0002", Seconds: 3 * 60 * 60})},
			"x: m4b×2!several_books"},
		"chapters of a book in books":    {[]bookfiles.File{volume("Book 1, Chapter 1", "1", ".mp3", bookfiles.Book{Seconds: 600}), volume("Book 2, Chapter 1", "2", ".mp3", bookfiles.Book{Seconds: 600})}, "x: mp3×2"},
		"forms of two books of a series": {[]bookfiles.File{file("x/Rivergate.epub", in("Rivergate", "1")), file("x/Rivergate - Ash.m4b", in("Rivergate - Ash", "2"))}, "x: m4b×1\nx: epub×1"},
		"two books with one title":       {[]bookfiles.File{file("x/a.epub", in("Rivergate", "1")), file("x/b.m4b", in("Rivergate", "2"))}, "x: m4b×1\nx: epub×1"},
		"another book in a folder below": {[]bookfiles.File{file("x/Rivergate.m4b", in("Rivergate", "1")), file("x/Rivergate - Ash/a.pdf", bookfiles.Book{Title: "Rivergate - Ash, Book 2"}), file("x/Rivergate - Ash/a.epub", in("Rivergate - Ash", "2"))},
			"x: m4b×1\nx/Rivergate - Ash: epub×1 pdf×1"},
		"a subtitle or another book":        {[]bookfiles.File{file("x/Rivergate.epub", called("Rivergate")), file("x/Rivergate - Ash.m4b", called("Rivergate - Ash"))}, "x: m4b×1 epub×1!titles_differ"},
		"a series or another book":          {[]bookfiles.File{file("x/a.epub", in("Rivergate", "")), file("x/b.m4b", in("Rivergate, Book 2", ""))}, "x: m4b×1 epub×1!titles_differ"},
		"one number written two ways":       {[]bookfiles.File{file("x/a.epub", called("Rivergate, Book 1")), file("x/b.m4b", called("Rivergate, Vol. 1"))}, "x: m4b×1\nx: epub×1"},
		"the same place":                    {[]bookfiles.File{file("x/a.epub", in("Rivergate", "2")), file("x/b.m4b", in("Rivergate - Ash", "2"))}, "x: m4b×1 epub×1"},
		"a novel":                           {[]bookfiles.File{file("x/a.epub", called("Ash")), file("x/b.m4b", called("Ash: A Novel"))}, "x: m4b×1 epub×1"},
		"the series before the title":       {[]bookfiles.File{file("x/a.epub", called("Ash")), file("x/b.m4b", called("Rivergate 2 - Ash"))}, "x: m4b×1 epub×1"},
		"the series after the title":        {[]bookfiles.File{file("x/a.epub", called("Ash")), file("x/b.m4b", called("Ash: Rivergate, Book 2"))}, "x: m4b×1 epub×1"},
		"the author before the title":       {[]bookfiles.File{file("x/a.epub", in("Ash", "")), file("x/Mara Ellwood - Ash.m4b", bare)}, "x: m4b×1 epub×1"},
		"disc folders named after the book": {[]bookfiles.File{file("Salt Lantern CD1/01.mp3", part(book, 1)), file("Salt Lantern CD2/01.mp3", part(book, 1))}, ": mp3×2"},
		"mp3 set beside the m4b":            {[]bookfiles.File{file("x/01.mp3", part(book, 1)), file("x/02.mp3", part(book, 2)), file("x/all.m4b", book)}, "x: mp3×2 m4b×1"},
		"sorted by kind":                    {[]bookfiles.File{file("x/Audio/01.mp3", part(book, 1)), file("x/Ebook/a.epub", ebook), file("x/Extras/map.pdf", ebook)}, "x: mp3×1 epub×1 +pdf"},
		"a full cast":                       {[]bookfiles.File{file("x/01.mp3", reader(part(book, 1), "Oren Pike")), file("x/02.mp3", reader(part(book, 2), "Lucia Marsh"))}, "x: mp3×2!narrators_differ"},
		"a chapter for an album":            {[]bookfiles.File{file("x/Salt 1.mp3", named(part(book, 1), "The Lamp")), file("x/Salt 2.mp3", named(part(book, 2), "The Tide"))}, "x: mp3×2!albums_differ"},
		"the disc in the album":             {[]bookfiles.File{file("x/CD1/1.mp3", named(part(book, 1), "Salt Lantern CD 1")), file("x/CD2/1.mp3", named(part(book, 1), "Salt Lantern CD 2"))}, "x: mp3×2"},
		"two sets without tags": {[]bookfiles.File{file("x/Salt 01.mp3", bare), file("x/Salt 02.mp3", bare), file("x/Tide 01.mp3", bare), file("x/Tide 02.mp3", bare)},
			"x: mp3×2\nx: mp3×2"},
		"no numbers at all":            {[]bookfiles.File{file("x/Prologue.mp3", bare), file("x/The Lamp.mp3", bare)}, "x: mp3×2!order_unsure"},
		"books under one series album": {[]bookfiles.File{file("x/1 Salt.m4b", long(book)), file("x/2 Observatory.m4b", long(other))}, "x: m4b×1\nx: m4b×1"},
		"an epub of another book":      {[]bookfiles.File{file("x/a.m4b", book), file("x/b.epub", bookfiles.FerrymansLedger)}, "x: m4b×1\nx: epub×1"},
		"a few long files": {[]bookfiles.File{file("x/The Salt Lantern 01.mp3", hours("The Salt Lantern 01", "The Salt Lantern", 1)),
			file("x/The Salt Lantern 02.mp3", hours("The Salt Lantern 02", "The Salt Lantern", 2)), file("x/The Salt Lantern 03.mp3", hours("The Salt Lantern 03", "The Salt Lantern", 3))}, "x: mp3×3"},
		"long files counted 1 of 3": {[]bookfiles.File{file("x/Salt 1 of 3.m4b", hours("The Salt Lantern 1 of 3", "The Salt Lantern", 1)),
			file("x/Salt 2 of 3.m4b", hours("The Salt Lantern 2 of 3", "The Salt Lantern", 2)), file("x/Salt 3 of 3.m4b", hours("The Salt Lantern 3 of 3", "The Salt Lantern", 3))}, "x: m4b×3"},
		"two books in long files": {[]bookfiles.File{file("x/Salt 1.mp3", hours("Salt Lantern 1", "Lamps", 1)), file("x/Salt 2.mp3", hours("Salt Lantern 2", "Lamps", 2)),
			file("x/Tide 1.mp3", hours("Tide 1", "Lamps", 1)), file("x/Tide 2.mp3", hours("Tide 2", "Lamps", 2))}, "x: mp3×2\nx: mp3×2"},
		"a book named like its series": {[]bookfiles.File{file("x/Lamps.epub", called("Lamps")), file("x/Lamps - Night Ferry.epub", called("Lamps: Night Ferry")),
			file("x/Lamps.mobi", called("Lamps")), file("x/Lamps - Night Ferry.mobi", called("Lamps: Night Ferry")), file("x/Lamps - Night Ferry.jpg", ebook)}, "x: epub×1 mobi×1 +picture\nx: epub×1 mobi×1"},
		"parts that are books": {[]bookfiles.File{file("x/King Aldric, Part 1.epub", called("King Aldric, Part 1")), file("x/King Aldric, Part 2.epub", called("King Aldric, Part 2")),
			file("x/King Aldric, Part 2.mobi", called("King Aldric, Part 2"))}, "x: epub×1\nx: epub×1 mobi×1"},
		"parts in folders of their own": {[]bookfiles.File{file("King Aldric, Part 1/a.epub", called("King Aldric")), file("King Aldric, Part 1/cover.jpg", ebook), file("King Aldric, Part 2/b.epub", called("King Aldric"))},
			"King Aldric, Part 1: epub×1 +picture\nKing Aldric, Part 2: epub×1"},
		"long parts, halves or books":   {[]bookfiles.File{file("King Aldric, Part 1/a.m4b", hours("King Aldric, Part 1", "", 0)), file("King Aldric, Part 2/b.m4b", hours("King Aldric, Part 2", "", 0))}, ": m4b×2!albums_differ!several_books"},
		"long parts of one name":        {[]bookfiles.File{file("x/King Aldric Part 1.m4b", hours("King Aldric", "", 0)), file("x/King Aldric Part 2.m4b", hours("King Aldric", "", 0))}, "x: m4b×2!several_books"},
		"ebooks that do not say":        {[]bookfiles.File{file("x/01.epub", bare), file("x/02.epub", bare)}, "x: epub×1\nx: epub×1"},
		"one part number for all files": {[]bookfiles.File{file("x/King Aldric Part 2 - 01.mp3", part(called("King Aldric, Part 2"), 1)), file("x/King Aldric Part 2 - 02.mp3", part(called("King Aldric, Part 2"), 2))}, "x: mp3×2"},
		"a title with a sign":           {[]bookfiles.File{file("#Lantern/a.epub", ebook)}, "#Lantern: epub×1"},
		"a picture of the author":       {[]bookfiles.File{file("Mara/x/a.m4b", book), file("Mara/me.jpg", book)}, "Mara/x: m4b×1\n+Mara/me.jpg"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := shape(readFiles(t, c.files)); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestOrderOfNames(t *testing.T) {
	for name, c := range map[string]struct {
		paths []string // in the right order
		doubt DoubtKind
	}{
		"2 before 10":           {[]string{"Salt 1", "Salt 2", "Salt 10"}, PartMissing},
		"a number in the title": {[]string{"Catch 22 - 01", "Catch 22 - 02", "Catch 22 - 03"}, ""},
		"disc and track":        {[]string{"1-01 a", "1-02 z", "2-01 b"}, ""},
		"disc in the name":      {[]string{"Salt CD1 01", "Salt CD1 02", "Salt CD2 01"}, ""},
		"part in the name":      {[]string{"Salt Part 1", "Salt Part 2", "Salt Part 3"}, ""},
		"part in words":         {[]string{"Salt Part One", "Salt Part Two", "Salt Part Three"}, ""},
		"part and disc":         {[]string{"Part 1/CD1/1", "Part 1/CD2/1", "Part 2/CD1/1"}, ""},
		"pieces of chapters":    {[]string{"Chapter 1 Part 1", "Chapter 1 Part 2", "Chapter 2 Part 1", "Chapter 10 Part 1"}, OrderUnsure},
		"titles after numbers":  {[]string{"01 - Zebra", "02 - Apple 9", "03 - Mango"}, ""},
		"numbers run on":        {[]string{"CD1/01", "CD1/02", "CD2/03", "CD2/04"}, ""},
		"counted from 0":        {[]string{"00", "01", "02"}, ""},
		"a disc is not there":   {[]string{"CD1/01", "CD3/01"}, PartMissing},
		"the first is missing":  {[]string{"02", "03", "04"}, PartMissing},
	} {
		t.Run(name, func(t *testing.T) {
			var files []*found
			for _, p := range slices.Backward(c.paths) {
				dir, base := path.Split(p)
				_, at, _ := home(strings.TrimSuffix(dir, "/"))
				files = append(files, &found{File: File{Path: p}, dir: dir, stem: base, at: at})
			}
			parts, doubts := inOrder(files)
			for i, p := range parts {
				if p.Path != c.paths[i] {
					t.Fatalf("place %d is %q, want %q (%+v)", i+1, p.Path, c.paths[i], parts)
				}
			}
			switch {
			case c.doubt == "" && len(doubts) > 0, c.doubt != "" && (len(doubts) != 1 || doubts[0].Kind != c.doubt):
				t.Errorf("doubts %+v, want %q", doubts, c.doubt)
			}
		})
	}
}

// Names that count from 0 go before the tags as others do.
func TestNamesFromZeroBeforeTags(t *testing.T) {
	var files []bookfiles.File
	for i, name := range []string{"00 - Intro", "01 - One", "02 - Two"} {
		files = append(files, file("x/"+name+".mp3", bookfiles.Book{Album: "Salt", Title: name[5:], Track: 3 - i}))
	}
	f := readFiles(t, files)
	if got, want := shape(f), "x: mp3×3!order_differs"; got != want || f.Books[0].Forms[0].Parts[0].Path != "x/00 - Intro.mp3" {
		t.Errorf("got %s, want %s; first %s", got, want, f.Books[0].Forms[0].Parts[0].Path)
	}
}

// A folder with very many books is sorted before anybody gives up waiting.
func TestManyBooksInOneFolder(t *testing.T) {
	const n = 2000
	dir := t.TempDir()
	var files []bookfiles.File
	for i := range n {
		name := fmt.Sprintf("Lamp %d - The Tale of Keeper %d", i, i)
		files = append(files, file(name+".epub", bookfiles.Book{Title: name}))
	}
	if err := bookfiles.Write(dir, files); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	f, err := ReadFolder(ctx, dir, nil)
	if err != nil || ctx.Err() != nil || len(f.Books) != n {
		t.Errorf("%d books, %v, %v", len(f.Books), err, ctx.Err())
	}
}

func TestSortOutStops(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	u := &unit{files: []*found{{File: File{Path: "a.epub", Type: EPUB}, stem: "a"}}}
	if f, err := sortOut(ctx, map[string]*unit{"": u}, "x"); !errors.Is(err, context.Canceled) || len(f.Books) != 0 {
		t.Errorf("%+v %v", f, err)
	}
}

// A folder called part 2 with no part 1 beside it is a book of that name.
func TestPartInTheTitle(t *testing.T) {
	b := bookfiles.SaltLanternAudio
	b.Title = "King Aldric, Part 2"
	f := readFiles(t, []bookfiles.File{file("King Aldric, Part 2/01.mp3", b), file("King Aldric, Part 2/02.mp3", b)})
	if got, want := shape(f), "King Aldric, Part 2: mp3×2"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	same(t, "title", f.Books[0].Names.Titles, "King Aldric, Part 2")
}

func TestSeveralBooks(t *testing.T) {
	for title, want := range map[string]bool{
		"The Tidewater Lamps Trilogy":         true,
		"The Tidewater Lamps Trilogy, Book 1": false,
		"The Tidewater Lamps #1-3":            true,
		"Tidewater Lamps Books 1 & 2":         true,
		"Lamps 3-in-1":                        true,
		"The Night Train Collection":          false,
		"The Salt Lantern, Book 2":            false,
	} {
		f := Form{Parts: make([]Part, 2), Hints: Hints{Titles: []Hint{{Value: title}}}}
		if got := severalBooks(f) != ""; got != want {
			t.Errorf("%q: %v", title, got)
		}
	}
	chapters := Form{Parts: []Part{{File: File{Chapters: []Chapter{{"Book One: Salt", 0}, {"Chapter 1", 5}, {"Book Two", 9}}}}}}
	if severalBooks(chapters) == "" {
		t.Error("chapters that count books")
	}
}

func TestAgree(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"The Salt Lantern", "salt lantern (Unabridged)", true},
		{"The Tidewater Lamps 1 - The Salt Lantern", "The Salt Lantern", true},
		{"The Salt Lantern: A Novel", "The Salt Lantern", true},
		{"Café & Tide", "Cafe and Tide", true},
		{"Lamps", "Lamps of the Tide", false}, // another book that starts the same
		{"Lamps", "Children of Lamps", false},
		{"", "", false},
	} {
		if agree(c.a, c.b) != c.want || agree(c.b, c.a) != c.want {
			t.Errorf("%q and %q: want %v", c.a, c.b, c.want)
		}
	}
}

func TestCoverFile(t *testing.T) {
	pic := func(p string, size int64) Extra { return Extra{p, ExtraPicture, size} }
	for want, extras := range map[string][]Extra{
		"x/Cover.jpg":      {pic("x/back.jpg", 900), pic("x/Cover.jpg", 10), pic("x/folder.jpg", 500)},
		"x/salt cover.png": {pic("x/big.jpg", 900), pic("x/salt cover.png", 10)},
		"x/big.jpg":        {pic("x/small.jpg", 9), pic("x/big.jpg", 900), {"x/notes.txt", ExtraNote, 9000}},
		"":                 {{"x/notes.txt", ExtraNote, 9000}},
	} {
		if got := coverFile(extras); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestReadFolderLimits(t *testing.T) {
	dir := t.TempDir()
	if err := bookfiles.Write(dir, append(bookfiles.Set("collection"),
		bookfiles.File{Path: ".hidden/a.epub"}, bookfiles.File{Path: "@eaDir/a.epub"}, bookfiles.File{Path: "._a.epub"}, bookfiles.File{Path: "b.epub.part"})); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFolder(context.Background(), dir, nil)
	if err != nil || len(f.Books) != 1 || len(f.Refused) != 1 || f.Refused[0].Path != "b.epub.part" {
		t.Errorf("%+v %v", f, err)
	}
	// One file, as a download can be.
	f, err = ReadFolder(context.Background(), filepath.Join(dir, "The Night Train Collection.m4b"), nil)
	if err != nil || len(f.Books) != 1 || len(f.Books[0].Extras) != 0 {
		t.Errorf("%+v %v", f, err)
	}
	if _, err = ReadFolder(context.Background(), filepath.Join(dir, "gone"), nil); whyOf(err) != Unreadable || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder that is not there: %v", err)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if _, err = ReadFolder(stopped, dir, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}

// A link is read only when the caller says it counts.
func TestLinks(t *testing.T) {
	outside, dir := t.TempDir(), t.TempDir()
	target, link := filepath.Join(outside, "a.epub"), filepath.Join(dir, "b.epub")
	if err := os.WriteFile(target, bookfiles.Make("epub", bookfiles.SaltLantern), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	f, err := ReadFolder(context.Background(), dir, nil)
	if err != nil || len(f.Books) != 0 || len(f.Refused) != 1 {
		t.Errorf("not followed: %+v %v", f, err)
	}
	f, err = ReadFolder(context.Background(), dir, func(p string) (os.FileInfo, bool) { fi, err := os.Stat(p); return fi, err == nil })
	if err != nil || len(f.Books) != 1 {
		t.Errorf("followed: %+v %v", f, err)
	}
	folder := filepath.Join(dir, "folder")
	if err := os.Symlink(outside, folder); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadFolder(context.Background(), folder, nil); whyOf(err) != Unsupported {
		t.Errorf("a folder that is a link: %v", err)
	}
}

func TestVolumeIn(t *testing.T) {
	for name, want := range map[string][2]string{
		"Rivergate, Vol. 1":                      {"rivergate", "1"},
		"Rivergate.Vol.02":                       {"rivergate", "2"},
		"01 - Rivergate - Book Two":              {"rivergate", "2"},
		"Ash (The Rivergate, #1.5) (Unabridged)": {"rivergate", "1.5"},
		"Ash: Rivergate, Book 3":                 {"rivergate", "3"},
		"Book 4":                                 {"", "4"},
		"Rivergate, Books 1-3":                   {"", ""},
		"Rivergate, Part 1":                      {"", ""},
		"Notebook 7":                             {"", ""},
	} {
		if series, place := volumeIn(name); series != want[0] || place != want[1] {
			t.Errorf("%q: %q %q", name, series, place)
		}
	}
}
