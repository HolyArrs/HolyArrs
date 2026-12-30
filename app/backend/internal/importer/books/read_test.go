package books

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
)

// readBytes reads a file from memory the way ReadFile does.
func readBytes(t testing.TB, name string, b []byte) (File, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return ReadFile(p)
}

func whyOf(err error) Why {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Why
	}
	return ""
}

func values(list []Hint) []string {
	var out []string
	for _, h := range list {
		if !slices.Contains(out, h.Value) {
			out = append(out, h.Value)
		}
	}
	return out
}

func same(t *testing.T, what string, got []Hint, want ...string) {
	t.Helper()
	if !slices.Equal(values(got), want) {
		t.Errorf("%s: got %q, want %q", what, values(got), want)
	}
	for _, h := range got {
		if h.From == "" || h.From == FromTag && h.Field == "" {
			t.Errorf("%s: %+v does not say where it is from", what, h)
		}
	}
}

func TestReadEveryKind(t *testing.T) {
	b := bookfiles.SaltLantern
	b.Title, b.Authors, b.Series, b.Place = "The Salt & the Lántern", []string{"Mara Ellwood", "Tobias Renn"}, "The Tidewater Lamps", "1.5"
	packed := b
	packed.Packed = true
	for _, c := range []struct {
		name, kind string
		book       bookfiles.Book
		subtitle   bool
		series     bool
		asin       bool
		cover      bool
	}{
		{"a.epub", EPUB, b, true, true, true, true},
		{"a.pdf", PDF, b, false, false, false, false},
		{"packed.pdf", PDF, packed, false, false, false, false},
		{"a.mobi", MOBI, b, false, false, true, true},
		{"a.azw3", AZW3, b, false, false, true, true},
		{"a.mp3", MP3, b, true, true, true, true},
		{"a.m4b", M4B, b, true, true, true, true},
		{"wrong name.txt", EPUB, b, true, true, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ext := filepath.Ext(c.name)
			if ext == ".txt" {
				ext = ".epub"
			}
			raw := bookfiles.Make(ext, c.book)
			f, err := readBytes(t, c.name, raw)
			if err != nil {
				t.Fatal(err)
			}
			if f.Type != c.kind || f.Size != int64(len(raw)) {
				t.Errorf("type %q size %d", f.Type, f.Size)
			}
			h := f.Hints
			same(t, "title", h.Titles, b.Title)
			same(t, "authors", h.Authors, b.Authors...)
			same(t, "isbn", h.ISBNs, b.ISBN)
			same(t, "language", h.Languages, "en")
			same(t, "publisher", h.Publishers, b.Publisher)
			if c.subtitle {
				same(t, "subtitle", h.Subtitles, b.Subtitle)
			}
			if c.asin {
				same(t, "asin", h.ASINs, b.ASIN)
			}
			if c.series && (len(h.Series) != 1 || h.Series[0].Value != b.Series || h.Series[0].Place != "1.5") {
				t.Errorf("series %+v", h.Series)
			}
			if c.cover != (f.Cover != nil) || c.cover && (f.Cover.MIME != "image/jpeg" || f.Cover.Width != 60 || f.Cover.Height != 90) {
				t.Errorf("cover %+v", f.Cover)
			}
		})
	}
}

func TestReadCover(t *testing.T) {
	want := bookfiles.Make("jpg", bookfiles.SaltLantern)
	for _, ext := range []string{".epub", ".mobi", ".mp3", ".m4b"} {
		p := filepath.Join(t.TempDir(), "a"+ext)
		if err := os.WriteFile(p, bookfiles.Make(ext, bookfiles.SaltLantern), 0o600); err != nil {
			t.Fatal(err)
		}
		got, c, err := ReadCover(p, nil)
		if err != nil || !bytes.Equal(got, want) || c == nil || c.Bytes != len(want) {
			t.Errorf("%s: %d bytes, %+v, %v", ext, len(got), c, err)
		}
	}
}

func TestReadAudioFacts(t *testing.T) {
	b := bookfiles.SaltLanternAudio
	b.Seconds, b.Narrators = 120, []string{"Imogen Vale", "Oren Pike"}
	b.Chapters = []string{"The Lamp", "The Tide", "The Keeper"}
	b.Track, b.Disc = 3, 2
	text, uncounted, changing := b, b, b
	text.TextTrack, uncounted.Uncounted, changing.Changing = true, true, true
	profile := func(p string) bookfiles.Book { x := b; x.Profile = p; return x }
	for _, c := range []struct {
		name    string
		book    bookfiles.Book
		profile string
		known   bool
	}{
		{"counted.mp3", b, "", true},
		{"uncounted.mp3", uncounted, "", true},
		{"changing.mp3", changing, "", false}, // a guess would be wrong, so there is none
		{"lc.m4b", b, "AAC-LC", true},
		{"text track.m4b", text, "AAC-LC", true},
		{"he.m4b", profile("HE-AAC"), "HE-AAC", true},
		{"hev2.m4b", profile("HE-AACv2"), "HE-AACv2", true},
		{"xhe.m4b", profile("xHE-AAC"), "xHE-AAC", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, err := readBytes(t, c.name, bookfiles.Make(filepath.Ext(c.name), c.book))
			if err != nil {
				t.Fatal(err)
			}
			if c.known != (f.LengthMS > 119_000 && f.LengthMS < 121_500) || !c.known && f.LengthMS != 0 {
				t.Errorf("length %d", f.LengthMS)
			}
			if c.known && f.Bitrate != int(float64(f.Size)*8000/float64(f.LengthMS)) {
				t.Errorf("bitrate %d for %d bytes in %d ms", f.Bitrate, f.Size, f.LengthMS)
			}
			if f.Profile != c.profile || f.Channels != 1 || f.Track != 3 || f.Disc != 2 {
				t.Errorf("profile %q, %d channels, track %d, disc %d", f.Profile, f.Channels, f.Track, f.Disc)
			}
			if len(f.Chapters) != 3 || f.Chapters[1] != (Chapter{"The Tide", 40_000}) {
				t.Errorf("chapters %+v", f.Chapters)
			}
			same(t, "narrators", f.Hints.Narrators, "Imogen Vale", "Oren Pike")
		})
	}
}

func TestReadOldEpub(t *testing.T) {
	e := bookfiles.Entries(bookfiles.SaltLantern)
	e[2].Data = `<?xml version="1.0" encoding="iso-8859-1"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
<dc:title>Caf` + "\xe9" + ` &eacute; Tide (Unabridged)</dc:title>
<dc:creator opf:role="aut" opf:file-as="Ellwood, Mara">Ellwood, Mara</dc:creator>
<dc:contributor opf:role="nrt">Imogen Vale</dc:contributor><dc:contributor opf:role="bkp">a program</dc:contributor>
<dc:identifier opf:scheme="ISBN">978-0-00-110001-5</dc:identifier><dc:identifier opf:scheme="MOBI-ASIN">B0FAKE0001</dc:identifier>
<dc:identifier opf:scheme="ISBN">9780001100016</dc:identifier>
<dc:language>eng</dc:language><meta name="calibre:series" content="The Tidewater Lamps"/><meta name="calibre:series_index" content="2.0"/>
<meta name="cover" content="pic"/></metadata>
<manifest><item id="one" href="one.xhtml"/><item id="pic" href="cover%2Ejpg"/></manifest><spine><itemref idref="one"/></spine></package>`
	f, err := readBytes(t, "a.epub", bookfiles.Zip(e...))
	if err != nil {
		t.Fatal(err)
	}
	same(t, "title", f.Hints.Titles, "Café é Tide (Unabridged)")
	same(t, "authors", f.Hints.Authors, "Ellwood, Mara")
	same(t, "narrators", f.Hints.Narrators, "Imogen Vale")
	same(t, "isbn", f.Hints.ISBNs, "9780001100015")
	same(t, "asin", f.Hints.ASINs, "B0FAKE0001")
	same(t, "language", f.Hints.Languages, "en")
	same(t, "abridged", f.Hints.Abridged, "unabridged")
	if len(f.Hints.Series) != 1 || f.Hints.Series[0].Place != "2" || f.Cover == nil {
		t.Errorf("series %+v cover %+v", f.Hints.Series, f.Cover)
	}
}

// Fonts are scrambled in many books without a lock.
func TestScrambledFontIsNoLock(t *testing.T) {
	font := bookfiles.Entry{Name: "META-INF/encryption.xml", Data: `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/></EncryptedData></encryption>`}
	if _, err := readBytes(t, "a.epub", bookfiles.Zip(append(bookfiles.Entries(bookfiles.SaltLantern), font)...)); err != nil {
		t.Error(err)
	}
}

func TestPeople(t *testing.T) {
	for in, want := range map[string][]string{
		"Mara Ellwood":                         {"Mara Ellwood"},
		"Ellwood, Mara":                        {"Ellwood, Mara"},
		"Mara Ellwood, Tobias Renn":            {"Mara Ellwood", "Tobias Renn"},
		"Mara Ellwood & Tobias Renn":           {"Mara Ellwood", "Tobias Renn"},
		"Ellwood, Mara; Renn, Tobias":          {"Ellwood, Mara", "Renn, Tobias"},
		"Mara Ellwood and Tobias Renn":         {"Mara Ellwood", "Tobias Renn"},
		"Mara Ellwood/Tobias Renn/Imogen Vale": {"Mara Ellwood", "Tobias Renn", "Imogen Vale"},
		"Read by Imogen Vale":                  {"Imogen Vale"},
		"Longshore":                            {"Longshore"},
		"Alexandra Sandover":                   {"Alexandra Sandover"},
		"Unknown Artist":                       nil,
	} {
		if got := values(addPeople(nil, in, FromTag, "x")); !slices.Equal(got, want) {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
}

func TestHintsOfNames(t *testing.T) {
	h := nameHints("02 - The Drowned Observatory (Abridged) [B0FAKE0013] {Imogen Vale}", FromFolderName)
	same(t, "title", h.Titles, "The Drowned Observatory")
	same(t, "asin", h.ASINs, "B0FAKE0013")
	same(t, "abridged", h.Abridged, "abridged")
	h = nameHints("The.Salt.Lantern.UNABRIDGED.9780001100015", FromFileName)
	same(t, "isbn", h.ISBNs, "9780001100015")
	same(t, "abridged", h.Abridged, "unabridged")
	same(t, "a number for a title", nameHints("1984", FromFileName).Titles, "1984")
	if h = nameHints("Track 07", FromFileName); len(h.Titles) > 0 {
		t.Errorf("a track number is no title: %+v", h.Titles)
	}
}

func TestSeriesPlace(t *testing.T) {
	for in, want := range map[string][2]string{
		"The Tidewater Lamps, Book 2":    {"The Tidewater Lamps", "2"},
		"The Tidewater Lamps #1.5":       {"The Tidewater Lamps", "1.5"},
		"The Tidewater Lamps, Books 1-3": {"The Tidewater Lamps, Books 1-3", ""},
		"The Tidewater Lamps Book 1-3":   {"The Tidewater Lamps", "1-3"},
		"Area 51":                        {"Area 51", ""},
	} {
		if name, place := splitPlace(in); name != want[0] || place != want[1] {
			t.Errorf("%q gave %q %q", in, name, place)
		}
	}
}

// Several people in one tag are parted by a NUL, in any encoding.
func TestSeveralValuesInOneTag(t *testing.T) {
	var body []byte
	for _, f := range []string{"TPE1\x03Mara Ellwood\x00Tobias Renn", "TCOM\x01\xFF\xFEI\x00 \x00V\x00\x00\x00\xFF\xFEO\x00 \x00P\x00",
		"TXXX\x03NARRATOR\x00Lucia Marsh\x00Ada Finch\x00", "MVNM\x03The Tidewater Lamps", "MVIN\x032/5"} {
		body = append(append(body, f[:4]...), 0, 0, 0, byte(len(f)-4), 0, 0)
		body = append(body, f[4:]...)
	}
	data := append([]byte{'I', 'D', '3', 4, 0, 0, 0, 0, byte(len(body) >> 7), byte(len(body) & 0x7F)}, body...)
	f, err := readBytes(t, "a.mp3", append(data, bookfiles.Make("mp3", bookfiles.Book{})...))
	if err != nil {
		t.Fatal(err)
	}
	same(t, "authors", f.Hints.Authors, "Mara Ellwood", "Tobias Renn")
	same(t, "narrators", f.Hints.Narrators, "I V", "O P", "Lucia Marsh", "Ada Finch")
	if len(f.Hints.Series) != 1 || f.Hints.Series[0].Place != "2" {
		t.Errorf("series %+v", f.Hints.Series)
	}
}
