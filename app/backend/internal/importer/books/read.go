package books

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"  // covers
	_ "image/jpeg" // covers
	_ "image/png"  // covers
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp" // covers
)

// Limits on what is read of one file. A real book stays far below them.
const (
	maxDirectory = 4 << 20  // the list of files at the end of an epub
	maxText      = 4 << 20  // one unpacked xml file, one pdf stream
	maxPicture   = 16 << 20 // one unpacked cover
	maxEbookRead = 48 << 20 // everything read of one ebook
	maxHints     = 40       // values kept for each kind of hint
)

// errBudget says a file made the reader read past maxEbookRead.
var errBudget = errors.New("read budget used up")

// budget is a reader that stops after left bytes, so a file whose parts point
// at each other cannot keep it busy.
type budget struct {
	r    io.ReaderAt
	left int64
}

func (b *budget) ReadAt(p []byte, off int64) (int, error) {
	if b.left -= int64(len(p)); b.left < 0 {
		return 0, errBudget
	}
	return b.r.ReadAt(p, off)
}

// part reads n bytes at off, no more than limit.
func (b *budget) part(off, n, limit int64) ([]byte, error) {
	if off < 0 || n < 0 {
		return nil, errOutside
	}
	if n > limit {
		return nil, errBudget
	}
	out := make([]byte, n)
	if got, err := b.ReadAt(out, off); int64(got) < n {
		if err == nil || errors.Is(err, io.EOF) {
			err = errOutside
		}
		return nil, err
	}
	return out, nil
}

// errOutside says a file points outside itself.
var errOutside = errors.New("points outside the file")

// ReadFile reads one book file. A file that is no book, broken, locked or past
// a limit gives a *Refusal; a locked one also gives the hints it shows openly.
func ReadFile(path string) (File, error) {
	out, _, err := readFile(path, nil)
	return out, err
}

// ReadCover reads the embedded cover of a book file, nil when it has none.
// linked is as in ReadFolder.
func ReadCover(path string, linked func(string) (os.FileInfo, bool)) ([]byte, *Cover, error) {
	f, data, err := readFile(path, linked)
	if err != nil {
		return nil, nil, err
	}
	return data, f.Cover, nil
}

// readFile reads the file and its cover. linked, when given, says which links
// count as the file they point to.
func readFile(path string, linked func(string) (os.FileInfo, bool)) (File, []byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return File{}, nil, unreadable(err)
	}
	if !fi.Mode().IsRegular() {
		ok := false
		if linked != nil {
			_, ok = linked(path)
		}
		if !ok {
			return File{}, nil, refuse(Unsupported, "not a plain file")
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return File{}, nil, unreadable(err)
	}
	defer func() { _ = f.Close() }()
	if fi, err = f.Stat(); err != nil {
		return File{}, nil, unreadable(err)
	}
	if !fi.Mode().IsRegular() {
		return File{}, nil, refuse(Unsupported, "not a plain file")
	}
	out, cover, err := read(f, fi.Size(), strings.ToLower(filepath.Ext(path)))
	out.Size = fi.Size()
	var r *Refusal
	if err != nil && !errors.As(err, &r) {
		var disk *os.PathError
		switch {
		case errors.As(err, &disk):
			err = unreadable(err)
		case errors.Is(err, errBudget):
			err = refuse(PastLimit, "it points back and forth more than a book does")
		default:
			err = refuse(Damaged, err.Error())
		}
	}
	return out, cover, err
}

func unreadable(err error) error {
	return &Refusal{Why: Unreadable, Detail: err.Error(), Err: err}
}

// read tells the kind of file by its first bytes and reads it.
func read(r io.ReaderAt, size int64, ext string) (File, []byte, error) {
	if size == 0 {
		return File{}, nil, refuse(Damaged, "the file is empty")
	}
	head := make([]byte, 1024)
	n, err := r.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return File{}, nil, err
	}
	head = head[:n]
	b := &budget{r: r, left: maxEbookRead}
	var out File
	var cover []byte
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		out, cover, err = readEPUB(b, size)
	case bytes.Contains(head, []byte("%PDF-")):
		out, err = readPDF(b, size, int64(bytes.Index(head, []byte("%PDF-"))))
	case len(head) > 68 && string(head[60:68]) == "BOOKMOBI":
		out, cover, err = readMOBI(b, size)
	case len(head) > 12 && string(head[4:8]) == "ftyp":
		out, cover, err = readM4B(r, size)
	case bytes.HasPrefix(head, []byte("ID3")), ext == ".mp3" && !otherKind(head):
		out, cover, err = readMP3(r, size)
	case zeros(head):
		return File{}, nil, refuse(Damaged, "the file starts with nothing but zeros")
	default:
		return File{}, nil, refuse(Unsupported, "not a book file that can be read")
	}
	if out.Cover = coverOf(cover); out.Cover == nil {
		cover = nil
	}
	return out, cover, err
}

func otherKind(head []byte) bool {
	for _, magic := range []string{"fLaC", "OggS", "RIFF", "Rar!", "7z\xBC\xAF", "\x1a\x45\xdf\xa3"} {
		if bytes.HasPrefix(head, []byte(magic)) {
			return true
		}
	}
	return false
}

// zeros says nothing is written yet, as in a download that reserved its space.
func zeros(b []byte) bool { return len(bytes.Trim(b, "\x00")) == 0 }

// coverOf describes a picture; nil when it is none. Only its header is read,
// so a picture that claims a giant size costs nothing.
func coverOf(b []byte) *Cover {
	if len(b) == 0 {
		return nil
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return &Cover{MIME: http.DetectContentType(b), Width: c.Width, Height: c.Height, Bytes: len(b)}
}
