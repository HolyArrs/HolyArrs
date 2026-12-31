package bookfiles

import (
	"fmt"
	"slices"
	"strings"
)

// The made-up books the sets are built from.
var (
	SaltLantern = Book{Title: "The Salt Lantern", Subtitle: "A Novel", Authors: []string{"Mara Ellwood"}, Series: "The Tidewater Lamps", Place: "1",
		ISBN: ISBN(110001), ASIN: "B0FAKE0001", Language: "en", Publisher: "Harrow & Finch", Cover: true}
	SaltLanternAudio = Book{Title: "The Salt Lantern", Authors: []string{"Mara Ellwood"}, Narrators: []string{"Imogen Vale"}, Series: "The Tidewater Lamps", Place: "1",
		ASIN: "B0FAKE0002", Language: "en", Publisher: "Finch Audio", Cover: true}
	FerrymansLedger = Book{Title: "The Ferryman's Ledger", Authors: []string{"Mara Ellwood"}, Series: "The Tidewater Lamps", Place: "1.5",
		ISBN: ISBN(120001), Language: "en", Publisher: "Harrow & Finch"}
	DrownedObservatoryAudio = Book{Title: "The Drowned Observatory", Authors: []string{"Mara Ellwood"}, Narrators: []string{"Imogen Vale"},
		Series: "The Tidewater Lamps", Place: "2", ASIN: "B0FAKE0013", Language: "en", Publisher: "Finch Audio", Cover: true}
	NightTrains = Book{Title: "Night Trains, Short Nights", Authors: []string{"Tobias Renn"}, Narrators: []string{"Tobias Renn"}, ASIN: "B0FAKE0016", Publisher: "Longshore Audio"}
)

// parts makes n parts of an audiobook. name gives the path of part i (from 1),
// and tag may change what it says.
func parts(b Book, n int, name func(i int) string, tag func(i int, b *Book)) []File {
	var out []File
	for i := 1; i <= n; i++ {
		p := b
		p.Album, p.Title, p.Track, p.Seconds = b.Title, fmt.Sprintf("Chapter %d", i), i, 5
		if tag != nil {
			tag(i, &p)
		}
		out = append(out, made(name(i), p))
	}
	return out
}

func plain(name, data string) File { return File{name, []byte(data)} }

// sets are folders as they come, one for each odd case.
var sets = map[string]func() []File{
	// An m4b, an epub and a mobi of one book side by side.
	"both-forms": func() []File {
		audio := SaltLanternAudio
		audio.Chapters = []string{"The Lamp", "The Tide", "The Keeper"}
		return []File{made("Mara Ellwood/The Salt Lantern/The Salt Lantern.m4b", audio), made("Mara Ellwood/The Salt Lantern/The Salt Lantern.epub", SaltLantern),
			made("Mara Ellwood/The Salt Lantern/The Salt Lantern.mobi", SaltLantern), made("Mara Ellwood/The Salt Lantern/cover.jpg", SaltLantern)}
	},
	// 80 parts whose names sort wrongly as text, with a cover, a cue sheet and notes.
	"eighty-parts": func() []File {
		out := parts(DrownedObservatoryAudio, 80, func(i int) string {
			return fmt.Sprintf("Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory/The Drowned Observatory - %d.mp3", i)
		}, nil)
		dir := "Mara Ellwood/The Tidewater Lamps/2 - The Drowned Observatory/"
		return append(out, made(dir+"cover.jpg", DrownedObservatoryAudio), plain(dir+"book.cue", "FILE"), plain(dir+"book.nfo", "made up"))
	},
	// Two discs with the same file names; the track tags begin again.
	"same-names": func() []File {
		return parts(SaltLanternAudio, 6, func(i int) string { return fmt.Sprintf("The Salt Lantern/CD%d/Track %02d.mp3", 1+(i-1)/3, 1+(i-1)%3) },
			func(i int, b *Book) { b.Track, b.Title = 1+(i-1)%3, fmt.Sprintf("Track %02d", 1+(i-1)%3) })
	},
	// Folders Part 1 and Part 2 with discs in them.
	"parts-and-discs": func() []File {
		return parts(SaltLanternAudio, 8, func(i int) string {
			return fmt.Sprintf("The Salt Lantern/Part %d/Disc %d/%02d.mp3", 1+(i-1)/4, 1+(i-1)/2%2, 1+(i-1)%2)
		}, func(_ int, b *Book) { b.Track = 0 })
	},
	// The names count one way and the tags the other.
	"order-differs": func() []File {
		return parts(SaltLanternAudio, 4, func(i int) string { return fmt.Sprintf("The Salt Lantern/%02d.mp3", i) }, func(i int, b *Book) { b.Track = 5 - i })
	},
	// Every tag says Track 01.
	"all-track-01": func() []File {
		return parts(SaltLanternAudio, 12, func(i int) string { return fmt.Sprintf("The Salt Lantern/Salt Lantern %d.mp3", i) },
			func(_ int, b *Book) { b.Track, b.Title = 1, "Track 01" })
	},
	// Part 3 of 5 is not there.
	"part-missing": func() []File {
		return slices.Delete(parts(SaltLanternAudio, 5, func(i int) string { return fmt.Sprintf("The Salt Lantern/%02d.mp3", i) }, nil), 2, 3)
	},
	// No tags at all.
	"no-tags": func() []File {
		return parts(Book{}, 3, func(i int) string { return fmt.Sprintf("The Salt Lantern/%02d - The Salt Lantern.mp3", i) },
			func(_ int, b *Book) { *b = Book{Seconds: 5} })
	},
	// The audio in a folder of its own beside the epub.
	"nested-audio": func() []File {
		out := parts(SaltLanternAudio, 3, func(i int) string { return fmt.Sprintf("The Salt Lantern/The Salt Lantern (mp3 64k)/%02d.mp3", i) }, nil)
		return append(out, made("The Salt Lantern/The Salt Lantern.epub", SaltLantern))
	},
	// A pdf of maps beside the audio is no ebook.
	"companion-pdf": func() []File {
		return []File{made("The Salt Lantern/The Salt Lantern.m4b", SaltLanternAudio), made("The Salt Lantern/Maps.pdf", Book{Title: "Maps"})}
	},
	// Three books in one folder, one of them in parts.
	"several-books": func() []File {
		out := parts(SaltLanternAudio, 3, func(i int) string { return fmt.Sprintf("Mara Ellwood/Salt Lantern %02d.mp3", i) }, nil)
		return append(out, made("Mara Ellwood/The Drowned Observatory.mp3", DrownedObservatoryAudio), made("Mara Ellwood/The Ferryman's Ledger.epub", FerrymansLedger),
			made("Mara Ellwood/The Ferryman's Ledger.azw3", FerrymansLedger), made("Mara Ellwood/The Ferryman's Ledger.jpg", FerrymansLedger))
	},
	// One book read by two people, whole each time.
	"two-narrators": func() []File {
		other := SaltLanternAudio
		other.Narrators, other.ASIN = []string{"Oren Pike", "Lucia Marsh"}, "B0FAKE0003"
		return []File{made("The Salt Lantern/The Salt Lantern (Imogen Vale).m4b", SaltLanternAudio), made("The Salt Lantern/The Salt Lantern (Full Cast).m4b", other)}
	},
	// A whole trilogy in one file.
	"trilogy": func() []File {
		b := SaltLanternAudio
		b.Title, b.Place, b.ASIN, b.TextTrack = "The Tidewater Lamps Trilogy", "1-3", "", true
		b.Chapters = []string{"Book One: The Salt Lantern", "Chapter 1", "Book Two: The Drowned Observatory", "Chapter 1", "Book Three: The Glass Harbour", "Chapter 1"}
		return []File{made("The Tidewater Lamps Trilogy.m4b", b)}
	},
	// One book that only sounds like several.
	"collection": func() []File {
		b := NightTrains
		b.Title = "The Night Train Collection"
		return []File{made("The Night Train Collection.m4b", b)}
	},
	// An abridged copy, a book between two others, xHE-AAC, a changing bitrate and packed details.
	"odd-files": func() []File {
		short, new, changing, maps := SaltLanternAudio, NightTrains, NightTrains, FerrymansLedger
		short.Album = "The Salt Lantern (Abridged)"
		new.Profile, changing.Changing, maps.Packed = "xHE-AAC", true, true
		return []File{made("abridged/The Salt Lantern.mp3", short), made("xhe/Night Trains.m4b", new), made("changing/Night Trains.mp3", changing), made("packed/The Ferryman's Ledger.pdf", maps)}
	},
	// A small Library: books in one form or both, audiobooks in parts, and one
	// chapter whose name is longer than any card.
	"shelf": func() []File {
		quiet := Book{Title: "Cartographers of the Quiet Sea", Authors: []string{"Tobias Renn", "Mara Ellwood"}, ISBN: ISBN(150001), Language: "en", Publisher: "Longshore"}
		market := Book{Title: "The Lighthouse Keeper of the Night Market", ISBN: ISBN(230001), Language: "ja"}
		out := parts(SaltLanternAudio, 38, func(i int) string {
			chapter := fmt.Sprintf("Chapter %d", i)
			if i == 2 {
				chapter = "A chapter whose name is so long that no card has room for all of it, whatever the size of the window"
			}
			return fmt.Sprintf("Mara Ellwood/The Salt Lantern/The Salt Lantern - %02d - %s.mp3", i, chapter)
		}, nil)
		out = append(out, parts(DrownedObservatoryAudio, 12, func(i int) string {
			return fmt.Sprintf("Mara Ellwood/The Drowned Observatory/The Drowned Observatory - %02d.mp3", i)
		}, nil)...)
		return append(out, made("Mara Ellwood/The Salt Lantern/The Salt Lantern - Mara Ellwood (2015).epub", SaltLantern),
			made("Mara Ellwood/The Ferryman's Ledger/The Ferryman's Ledger.epub", FerrymansLedger), made("Tobias Renn/Cartographers of the Quiet Sea/Cartographers of the Quiet Sea.epub", quiet),
			made("Tobias Renn/Night Trains, Short Nights/Night Trains, Short Nights.m4b", NightTrains), made("The Lighthouse Keeper of the Night Market/The Lighthouse Keeper of the Night Market.epub", market))
	},
	// Part 3 of 6 is not there, and the tags count the parts the other way.
	"unsure-parts": func() []File {
		b := SaltLanternAudio
		b.Title, b.Series, b.Place, b.ASIN = "The Long Watch", "", "", ""
		return slices.Delete(parts(b, 6, func(i int) string { return fmt.Sprintf("Mara Ellwood/The Long Watch/%02d.mp3", i) }, func(i int, b *Book) { b.Track = 7 - i }), 2, 3)
	},
	// Files that must be refused, each for its own reason.
	"refused": func() []File {
		locked := SaltLantern
		locked.Locked = true
		cut := func(name string, b Book) File {
			f := made(name, b)
			f.Data = f.Data[:len(f.Data)*2/3]
			return f
		}
		long := SaltLanternAudio
		long.Seconds = 60
		return []File{made("locked/a.epub", locked), made("locked/b.pdf", locked), made("locked/c.azw3", locked), made("locked/d.m4b", locked),
			cut("cut/a.epub", SaltLantern), cut("cut/b.pdf", SaltLantern), cut("cut/c.mobi", SaltLantern), cut("cut/d.m4b", long), cut("cut/e.mp3", long),
			plain("other/empty.epub", ""), plain("other/page.epub", "<html>not found</html>"), plain("other/zeros.m4b", strings.Repeat("\x00", 4096)), plain("other/tone.flac", "fLaC")}
	},
}

// Sets are the names of all sets.
func Sets() []string {
	var out []string
	for name := range sets {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Set makes the files of a set, nil when there is none of that name.
func Set(name string) []File {
	if set := sets[name]; set != nil {
		return set()
	}
	return nil
}
