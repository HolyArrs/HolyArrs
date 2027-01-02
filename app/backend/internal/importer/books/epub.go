package books

import (
	"archive/zip"
	"errors"
	"io"
	"net/url"
	"path"
	"strings"
)

// epub is an open epub. Names inside it are only ever looked up in its own
// list of files.
type epub struct {
	files map[string]*zip.File
}

// readEPUB reads the package document of an epub and its cover.
func readEPUB(b *budget, size int64) (File, []byte, error) {
	out := File{Type: EPUB}
	whole := b.left
	b.left = maxDirectory
	z, err := zip.NewReader(b, size)
	b.left = whole
	switch {
	case errors.Is(err, errBudget):
		return out, nil, refuse(PastLimit, "it lists more files than a book has")
	case err != nil && !errors.Is(err, zip.ErrInsecurePath):
		return out, nil, refuse(Damaged, "its list of files is missing or broken; the download may have stopped early")
	}
	e := epub{files: make(map[string]*zip.File, len(z.File))}
	for _, f := range z.File {
		if _, twice := e.files[f.Name]; !twice {
			e.files[f.Name] = f
		}
	}
	container, err := e.text("META-INF/container.xml")
	if err != nil {
		return out, nil, err
	}
	if container == nil {
		return out, nil, refuse(Unsupported, "a zip file that is not an epub")
	}
	root := rootFile(container)
	opf, err := e.text(root)
	if err != nil {
		return out, nil, err
	}
	if opf == nil {
		return out, nil, refuse(Damaged, "its book details file is missing")
	}
	p, err := parseOPF(opf)
	if err != nil {
		return out, nil, err
	}
	out.Hints = p.hints()
	if why := e.locked(); why != "" {
		return out, nil, refuse(Locked, why)
	}
	if !e.hasText(p, path.Dir(root)) {
		return out, nil, refuse(Damaged, "none of its text is there")
	}
	cover, err := e.cover(p, path.Dir(root))
	return out, cover, err
}

// text reads a small file of the epub; nil when it is not there.
func (e epub) text(name string) ([]byte, error) { return e.read(name, maxText) }

func (e epub) read(name string, limit int64) ([]byte, error) {
	f := e.files[name]
	if f == nil {
		return nil, nil
	}
	if f.Flags&1 != 0 {
		return nil, refuse(Locked, "the files in it need a password")
	}
	r, err := f.Open()
	if err != nil {
		return nil, refuse(Damaged, "a file in it cannot be unpacked")
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	switch {
	case errors.Is(err, errBudget) || int64(len(b)) > limit:
		return nil, refuse(PastLimit, "a file in it unpacks to more than a book holds")
	case err != nil:
		return nil, refuse(Damaged, "a file in it is broken")
	}
	return b, nil
}

// locked says how the epub is copy protected, "" when it is not. Fonts are
// often scrambled in books anyone can read, which does not count.
func (e epub) locked() string {
	switch {
	case e.files["META-INF/license.lcpl"] != nil:
		return "copy protected (Readium LCP)"
	case e.files["META-INF/sinf.xml"] != nil:
		return "copy protected (Apple)"
	case e.files["META-INF/encryption.xml"] == nil:
		return ""
	}
	b, err := e.text("META-INF/encryption.xml")
	if err != nil {
		return "copy protected"
	}
	locked := false
	_ = walkXML(b, func(el element) {
		if el.name != "EncryptionMethod" {
			return
		}
		switch el.attr["Algorithm"] {
		case "http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC":
			return
		}
		// The keys are encrypted in their own way; what they lock counts.
		locked = locked || !el.within("EncryptedKey")
	})
	if !locked {
		return ""
	}
	if e.files["META-INF/rights.xml"] != nil {
		return "copy protected (Adobe)"
	}
	return "copy protected"
}

// inside resolves an address in the package document to a name in the epub;
// "" when it points outside.
func inside(dir, href string) string {
	href, _, _ = strings.Cut(href, "#")
	if s, err := url.PathUnescape(href); err == nil {
		href = s
	}
	if href == "" || strings.Contains(href, "://") || strings.HasPrefix(href, "data:") {
		return ""
	}
	name := path.Join(dir, href)
	if strings.HasPrefix(href, "/") {
		name = path.Clean(href[1:])
	}
	if name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return ""
	}
	return name
}

func (e epub) hasText(p opf, dir string) bool {
	for _, id := range p.spine {
		if f := e.files[inside(dir, p.items[id].href)]; f != nil && f.UncompressedSize64 > 0 {
			return true
		}
	}
	return false
}

func (e epub) cover(p opf, dir string) ([]byte, error) {
	for _, href := range p.covers() {
		b, err := e.read(inside(dir, href), maxPicture)
		var r *Refusal
		if errors.As(err, &r) && r.Why == PastLimit {
			return nil, err
		}
		if coverOf(b) != nil {
			return b, nil
		}
	}
	return nil, nil
}
