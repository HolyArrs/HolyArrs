package books

import (
	"errors"
	"strings"
	"unicode/utf16"
)

// readPDF reads the Info dictionary and the XMP packet of a pdf. shift is
// where its header is.
func readPDF(b *budget, size, shift int64) (File, error) {
	out := File{Type: PDF}
	p := &pdfFile{r: b, size: size, shift: shift, rows: map[int]pdfRow{}, streams: map[int][]byte{}}
	if err := p.open(); err != nil {
		if errors.Is(err, errPDF) || errors.Is(err, errOutside) {
			err = refuse(Damaged, "its index is missing or broken; the download may have stopped early")
		}
		return out, err
	}
	if p.trailer["Encrypt"] != nil {
		return out, refuse(Locked, "encrypted")
	}
	root, ok := p.get(p.trailer["Root"]).(pdfDict)
	if !ok || p.get(root["Pages"]) == nil {
		return out, refuse(Damaged, "its pages are missing")
	}
	h := &out.Hints
	info, _ := p.get(p.trailer["Info"]).(pdfDict)
	h.title(p.str(info["Title"]), FromTag, "Title")
	h.Authors = addPeople(h.Authors, p.str(info["Author"]), FromTag, "Author")
	if lang := p.str(root["Lang"]); lang != "" {
		h.language(lang, "Lang")
	}
	if ref, ok := root["Metadata"].(pdfRef); ok {
		if v, at, err := p.object(ref.num); err == nil && at > 0 {
			if d, ok := v.(pdfDict); ok {
				if b, err := p.unpack(d, at); err == nil {
					h.xmp(b)
				}
			}
		}
	}
	if b.left < 0 {
		return out, errBudget
	}
	return out, nil
}

// str is a text string: UTF-16 or UTF-8 when it is marked so, else one byte a letter.
func (p *pdfFile) str(v any) string {
	s, _ := p.get(v).(string)
	switch {
	case strings.HasPrefix(s, "\xFE\xFF"):
		u := make([]uint16, 0, len(s)/2)
		for i := 2; i+1 < len(s); i += 2 {
			u = append(u, uint16(s[i])<<8|uint16(s[i+1]))
		}
		return clean(string(utf16.Decode(u)))
	case strings.HasPrefix(s, "\xEF\xBB\xBF"):
		return clean(s[3:])
	}
	r := make([]rune, len(s))
	for i := range len(s) {
		r[i] = rune(s[i])
	}
	return clean(string(r))
}

// xmp reads the metadata packet: Dublin Core and the ISBN publishers add.
func (h *Hints) xmp(b []byte) {
	_ = walkXML(b, func(e element) {
		v := clean(e.text)
		if v == "" {
			return
		}
		switch {
		case e.name == "li" && e.within("title"):
			h.title(v, FromTag, "xmp dc:title")
		case e.name == "li" && e.within("creator"):
			h.Authors = addPeople(h.Authors, v, FromTag, "xmp dc:creator")
		case e.name == "li" && e.within("publisher"):
			h.Publishers = addHint(h.Publishers, v, FromTag, "xmp dc:publisher")
		case e.name == "li" && e.within("language"):
			h.language(v, "xmp dc:language")
		case strings.EqualFold(e.name, "isbn"), strings.EqualFold(e.name, "eIsbn"):
			h.isbn(v, "xmp "+e.name)
		case e.name == "identifier":
			h.identifier(v, "", "xmp dc:identifier")
		}
	})
}
