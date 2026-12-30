package bookfiles

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Book is what a file is to say about itself. Empty fields are left out.
type Book struct {
	Title, Subtitle string
	Authors         []string
	Narrators       []string
	Series, Place   string
	ISBN, ASIN      string
	Language        string
	Publisher       string
	Cover           bool

	// Audio only.
	Album       string // the book's name where Title is a chapter's
	Track, Disc int
	Seconds     int // 10 when 0
	Chapters    []string
	TextTrack   bool   // an m4b keeps its chapters in a track of their own
	Profile     string // AAC-LC when empty; HE-AAC, HE-AACv2, xHE-AAC
	Uncounted   bool   // an mp3 whose first frame does not count the others
	Changing    bool   // an mp3 whose bitrate changes

	// Packed makes a pdf that keeps its index and details in packed streams.
	Packed bool
	// Locked makes the file say it is encrypted.
	Locked bool
}

func (b Book) seconds() int {
	if b.Seconds == 0 {
		return 10
	}
	return b.Seconds
}

// ISBN is an invented ISBN of 13 with a right check digit, as isbn in
// app/tests/fakes/books.mjs makes them.
func ISBN(n int) string {
	d := fmt.Sprintf("978000%06d", n)
	sum := 0
	for i := range d {
		sum += int(d[i]-'0') * (1 + 2*(i%2))
	}
	return d + string(rune('0'+(10-sum%10)%10))
}

// cover is a small one-colour picture that depends on the title.
func cover(title string) []byte {
	sum := 0
	for _, r := range title {
		sum = sum*31 + int(r)
	}
	img := image.NewRGBA(image.Rect(0, 0, 60, 90))
	for i := range 60 * 90 {
		img.Set(i%60, i/60, color.RGBA{byte(sum >> 16), byte(sum >> 8), byte(sum), 255})
	}
	var out bytes.Buffer
	_ = jpeg.Encode(&out, img, nil) // a buffer never fails
	return out.Bytes()
}

// Make builds a file of the kind its extension names.
func Make(ext string, b Book) []byte {
	switch strings.TrimPrefix(ext, ".") {
	case "epub":
		return epub(b)
	case "pdf":
		return pdf(b)
	case "mobi":
		return mobi(b, 6)
	case "azw3":
		return mobi(b, 8)
	case "m4b", "m4a":
		return m4b(b)
	case "mp3":
		return mp3(b)
	case "jpg":
		return cover(b.Title)
	}
	panic("bookfiles: no such kind: " + ext)
}

// File is a made file. Path has slashes and is relative.
type File struct {
	Path string
	Data []byte
}

func made(name string, b Book) File { return File{name, Make(path.Ext(name), b)} }

// Write puts the files under dir.
func Write(dir string, files []File) error {
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
