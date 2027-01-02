package books

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/books/bookfiles"
)

// bounded fails when read takes long or a lot of memory. The bounds are far
// above what a real book needs and far below what these files ask for.
func bounded(t *testing.T, read func()) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	read()
	runtime.ReadMemStats(&after)
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 150 {
		t.Errorf("allocated %d MB", used)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("took %v", took)
	}
}

// samples has one file of each kind, and the odd shapes of some.
func samples() map[string][]byte {
	b := bookfiles.SaltLanternAudio
	b.Chapters, b.Seconds, b.ISBN = []string{"The Lamp", "The Tide"}, 2, bookfiles.ISBN(110001)
	text, packed := b, b
	text.TextTrack, packed.Packed = true, true
	out := map[string][]byte{"packed.pdf": bookfiles.Make("pdf", packed), "text.m4b": bookfiles.Make("m4b", text)}
	for _, ext := range []string{"epub", "pdf", "mobi", "azw3", "mp3", "m4b"} {
		out["a."+ext] = bookfiles.Make(ext, b)
	}
	return out
}

// A file cut anywhere, or with wrong bytes anywhere, never crashes the reader
// and gives a file or a refusal.
func TestBrokenAnywhere(t *testing.T) {
	for name, whole := range samples() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ext := filepath.Ext(name)
			for n := range len(whole) {
				_, _, _ = read(bytes.NewReader(whole[:n]), int64(n), ext)
			}
			r := rand.New(rand.NewPCG(1, 2))
			b := make([]byte, len(whole))
			for range 20_000 {
				copy(b, whole)
				for range 1 + r.IntN(4) {
					at := r.IntN(len(b))
					switch r.IntN(3) {
					case 0:
						b[at] = byte(r.IntN(256))
					case 1:
						b[at] = 0xFF
					default:
						copy(b[at:], []byte{0x7F, 0xFF, 0xFF, 0xFF})
					}
				}
				_, _, _ = read(bytes.NewReader(b), int64(len(b)), ext)
			}
		})
	}
}

// Every kind that says where its end is refuses a file that stops early.
func TestCutShort(t *testing.T) {
	b := bookfiles.SaltLanternAudio
	b.Seconds = 60
	for _, ext := range []string{"epub", "pdf", "mobi", "azw3", "mp3", "m4b"} {
		whole := bookfiles.Make(ext, b)
		for _, n := range []int{len(whole) / 2, len(whole) * 9 / 10} {
			if _, err := readBytes(t, "a."+ext, whole[:n]); whyOf(err) != Damaged {
				t.Errorf("%s cut to %d of %d: %v", ext, n, len(whole), err)
			}
		}
	}
}

func TestHostileEpub(t *testing.T) {
	with := func(change func(e []bookfiles.Entry) []bookfiles.Entry) []byte {
		return bookfiles.Zip(change(bookfiles.Entries(bookfiles.SaltLantern))...)
	}
	opf := func(old, new string) []byte {
		return with(func(e []bookfiles.Entry) []bookfiles.Entry {
			if !strings.Contains(e[2].Data, old) {
				t.Fatalf("the epub has no %q", old)
			}
			e[2].Data = strings.Replace(e[2].Data, old, new, 1)
			return e
		})
	}
	bomb := strings.Repeat(" ", 200<<20)
	laughs := `<!DOCTYPE package [<!ENTITY a0 "ha">`
	for i := 1; i < 20; i++ {
		laughs += fmt.Sprintf(`<!ENTITY a%d "%s">`, i, strings.Repeat(fmt.Sprintf("&a%d;", i-1), 10))
	}
	for name, c := range map[string]struct {
		data []byte
		want Why // "" when it is read
	}{
		"details that unpack to 200 MB": {opf("<spine>", bomb+"<spine>"), PastLimit},
		"a cover that unpacks to 200 MB": {with(func(e []bookfiles.Entry) []bookfiles.Entry {
			e[len(e)-1].Data += bomb
			return e
		}), PastLimit},
		"100000 files": {with(func(e []bookfiles.Entry) []bookfiles.Entry {
			for i := range 100_000 {
				e = append(e, bookfiles.Entry{Name: fmt.Sprint(i)})
			}
			return e
		}), PastLimit},
		"details nested a million deep": {opf("<spine>", strings.Repeat("<a>", 1_000_000)+"<spine>"), PastLimit},
		"200000 titles":                 {opf("</metadata>", strings.Repeat("<title>x</title>", 200_000)+"</metadata>"), ""},
		"entities that grow":            {opf("<package", laughs+"]><package"), ""},
		"details outside the epub": {with(func(e []bookfiles.Entry) []bookfiles.Entry {
			e[1].Data = strings.Replace(e[1].Data, "OEBPS/content.opf", "../../../etc/passwd", 1)
			return e
		}), Damaged},
		"text outside the epub": {opf(`href="one.xhtml" media`, `href="../../../../etc/passwd" media`), Damaged},
		"no container":          {with(func(e []bookfiles.Entry) []bookfiles.Entry { return e[:1] }), Unsupported},
		"no details":            {with(func(e []bookfiles.Entry) []bookfiles.Entry { return e[:2] }), Damaged},
	} {
		t.Run(name, func(t *testing.T) {
			bounded(t, func() {
				if _, err := readBytes(t, "a.epub", c.data); whyOf(err) != c.want || c.want == "" && err != nil {
					t.Errorf("got %v, want %q", err, c.want)
				}
			})
		})
	}
	// An entity that names a file on disk is not read, and one that grows is not expanded.
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("do not show"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := with(func(e []bookfiles.Entry) []bookfiles.Entry {
		e[2].Data = strings.Replace(e[2].Data, "<package", laughs+`<!ENTITY s SYSTEM "file://`+secret+`">]><package`, 1)
		e[2].Data = strings.Replace(e[2].Data, "The Salt Lantern", "Salt &s; &a19;", 1)
		return e
	})
	f, err := readBytes(t, "a.epub", b)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "title", f.Hints.Titles, "Salt &s; &a19;")
}

func TestHostilePDF(t *testing.T) {
	file := func(objects string, trailer string) []byte {
		out := "%PDF-1.5\n" + objects
		return []byte(out + "xref\n0 1\n0000000000 65535 f \ntrailer\n" + trailer + "\nstartxref\n" + fmt.Sprint(len(out)) + "\n%%EOF")
	}
	loop := []byte("%PDF-1.5\nxref\n0 1\n0000000000 65535 f \ntrailer\n<</Root 1 0 R /Prev 9>>\nstartxref\n9\n%%EOF")
	many := []byte("%PDF-1.5\nxref\n0 2000000000\n0000000000 65535 f \ntrailer\n<</Root 1 0 R>>\nstartxref\n9\n%%EOF")
	packed := bookfiles.SaltLantern
	packed.Packed = true
	self := bytes.Replace(bookfiles.Make("pdf", packed), []byte("/Type /ObjStm /N 5 /First"), []byte("/Type /ObjStm /N 5 /Filte"), 1)
	for name, data := range map[string][]byte{
		"a table that points at itself":   loop,
		"a table of two billion rows":     many,
		"lists a million deep":            file("", "<</Root "+strings.Repeat("[", 1_000_000)),
		"an unfinished dictionary":        file("", strings.Repeat("<</A ", 100_000)),
		"an object stream without a head": self,
		"only a header":                   []byte("%PDF-1.7\n"),
	} {
		t.Run(name, func(t *testing.T) {
			bounded(t, func() {
				if _, err := readBytes(t, "a.pdf", data); whyOf(err) != Damaged {
					t.Errorf("got %v", err)
				}
			})
		})
	}
}

func TestHostileAudio(t *testing.T) {
	whole := bookfiles.Make("m4b", bookfiles.SaltLanternAudio)
	at := bytes.Index(whole, []byte("mvhd"))
	lies := bytes.Clone(whole)
	binary.BigEndian.PutUint32(lies[at+4+16:], 0xFFFFFFF0) // 1193 hours in a file of 4 KB
	if f, err := readBytes(t, "a.m4b", lies); err != nil || f.LengthMS != 0 || f.Bitrate != 0 {
		t.Errorf("a length that cannot be: %d ms, %d bits a second, %v", f.LengthMS, f.Bitrate, err)
	}
	tag := append([]byte("ID3\x03\x00\x00\x7F\x7F\x7F\x7F"), bookfiles.Make("mp3", bookfiles.Book{})...)
	bounded(t, func() {
		if _, err := readBytes(t, "a.mp3", tag); whyOf(err) != Damaged {
			t.Errorf("a tag longer than the file: %v", err)
		}
		if _, err := readBytes(t, "a.mp3", []byte(strings.Repeat("words ", 100_000))); whyOf(err) != Damaged {
			t.Errorf("a text file named mp3: %v", err)
		}
	})
}

// A file on disk may be huge and hold nothing.
func TestHugeEmptyFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.epub", "a.pdf", "a.mobi", "a.m4b", "a.mp3"} {
		p := filepath.Join(dir, name)
		head := bookfiles.Make(filepath.Ext(name), bookfiles.SaltLantern)
		if err := os.WriteFile(p, head[:200], 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, 1<<40); err != nil {
			t.Skipf("no sparse files here: %v", err)
		}
		bounded(t, func() {
			if _, err := ReadFile(p); whyOf(err) != Damaged {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
}
