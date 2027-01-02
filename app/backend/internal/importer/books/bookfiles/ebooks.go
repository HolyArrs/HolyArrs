package bookfiles

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"html"
	"strings"
	"unicode/utf16"
)

const text = "The tide does not wait."

// Entry is one file inside an epub.
type Entry struct{ Name, Data string }

// Zip packs entries, the first one unpacked, as an epub wants its mimetype.
func Zip(entries ...Entry) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for i, e := range entries {
		h := &zip.FileHeader{Name: e.Name, Method: zip.Deflate}
		if i == 0 {
			h.Method = zip.Store
		}
		w, err := z.CreateHeader(h)
		if err == nil {
			_, err = w.Write([]byte(e.Data))
		}
		if err != nil {
			panic(err) // a buffer never fails, so an entry is wrong
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// Entries are the files of an epub, for tests that change one.
func Entries(b Book) []Entry {
	esc := html.EscapeString
	var meta strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&meta, "    "+format+"\n", a...) }
	line(`<dc:identifier id="id">urn:uuid:0b5c0000-0000-4000-8000-000000000001</dc:identifier>`)
	line(`<dc:title id="t">%s</dc:title>`, esc(b.Title))
	if b.Subtitle != "" {
		line(`<dc:title id="st">%s</dc:title>`, esc(b.Subtitle))
		line(`<meta refines="#st" property="title-type">subtitle</meta>`)
	}
	for i, a := range b.Authors {
		line(`<dc:creator id="a%d">%s</dc:creator>`, i, esc(a))
		line(`<meta refines="#a%d" property="role" scheme="marc:relators">aut</meta>`, i)
	}
	if b.ISBN != "" {
		line(`<dc:identifier>urn:isbn:%s</dc:identifier>`, b.ISBN)
	}
	if b.ASIN != "" {
		line(`<dc:identifier>urn:asin:%s</dc:identifier>`, b.ASIN)
	}
	language := b.Language
	if language == "" {
		language = "en"
	}
	line(`<dc:language>%s</dc:language>`, language)
	if b.Publisher != "" {
		line(`<dc:publisher>%s</dc:publisher>`, esc(b.Publisher))
	}
	if b.Series != "" {
		line(`<meta property="belongs-to-collection" id="c">%s</meta>`, esc(b.Series))
		line(`<meta refines="#c" property="collection-type">series</meta>`)
		line(`<meta refines="#c" property="group-position">%s</meta>`, b.Place)
	}
	line(`<meta property="dcterms:modified">2024-01-01T00:00:00Z</meta>`)
	item := ""
	if b.Cover {
		item = `<item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>`
	}
	page := func(body string) string {
		return `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>` +
			esc(b.Title) + `</title></head><body>` + body + `</body></html>`
	}
	out := []Entry{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles>` +
			`<rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"OEBPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
` + meta.String() + `  </metadata>
  <manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="one" href="one.xhtml" media-type="application/xhtml+xml"/>` + item + `</manifest>
  <spine><itemref idref="one"/></spine>
</package>`},
		{"OEBPS/nav.xhtml", page(`<nav epub:type="toc"><ol><li><a href="one.xhtml">One</a></li></ol></nav>`)},
		{"OEBPS/one.xhtml", page("<h1>One</h1><p>" + text + "</p>")},
	}
	if b.Cover {
		out = append(out, Entry{"OEBPS/cover.jpg", string(cover(b.Title))})
	}
	if b.Locked {
		out = append(out, Entry{"META-INF/rights.xml", `<rights xmlns="http://ns.adobe.com/adept"/>`},
			Entry{"META-INF/encryption.xml", `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><EncryptedData xmlns="http://www.w3.org/2001/04/xmlenc#">` +
				`<EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><CipherData><CipherReference URI="OEBPS/one.xhtml"/></CipherData></EncryptedData></encryption>`})
	}
	return out
}

func epub(b Book) []byte { return Zip(Entries(b)...) }

func pdfText(s string) string {
	out := "<FEFF"
	for _, u := range utf16.Encode([]rune(s)) {
		out += fmt.Sprintf("%04X", u)
	}
	return out + ">"
}

func packed(b []byte) []byte {
	var out bytes.Buffer
	z := zlib.NewWriter(&out)
	_, _ = z.Write(b)
	_ = z.Close()
	return out.Bytes()
}

// pdf is a one-page pdf with an Info dictionary and an XMP packet.
func pdf(b Book) []byte {
	lang := b.Language
	if lang == "" {
		lang = "en"
	}
	li := func(kind, name string, values ...string) string {
		if len(values) == 0 || values[0] == "" {
			return ""
		}
		out := "<dc:" + name + "><rdf:" + kind + ">"
		for _, v := range values {
			out += "<rdf:li>" + html.EscapeString(v) + "</rdf:li>"
		}
		return out + "</rdf:" + kind + "></dc:" + name + ">"
	}
	xmp := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:prism="http://prismstandard.org/namespaces/basic/2.0/">` +
		li("Alt", "title", b.Title) + li("Seq", "creator", b.Authors...) + li("Bag", "publisher", b.Publisher)
	if b.ISBN != "" {
		xmp += "<prism:isbn>" + b.ISBN + "</prism:isbn>"
	}
	xmp += `</rdf:Description></rdf:RDF></x:xmpmeta>`
	page := "BT /F1 12 Tf 72 720 Td (" + text + ") Tj ET"
	stream := func(dict, data string) string {
		return fmt.Sprintf("<<%s /Length %d>>\nstream\n%s\nendstream", dict, len(data), data)
	}
	info := "<</Producer (made up)"
	if b.Title != "" {
		info += " /Title " + pdfText(b.Title)
	}
	if len(b.Authors) > 0 {
		info += " /Author " + pdfText(strings.Join(b.Authors, "; "))
	}
	objects := []string{ // object 1 and on
		"<</Type /Catalog /Pages 2 0 R /Metadata 6 0 R /Lang (" + lang + ")>>",
		"<</Type /Pages /Kids [3 0 R] /Count 1>>",
		"<</Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 5 0 R /Resources <</Font <</F1 4 0 R>>>>>>",
		"<</Type /Font /Subtype /Type1 /BaseFont /Helvetica>>",
		stream("", page),
		stream("/Type /Metadata /Subtype /XML", xmp),
		info + ">>",
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.5\n%\xE2\xE3\xCF\xD3\n")
	at := make([]int, len(objects)+3)
	put := func(num int, body string) {
		at[num] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	trailer := "/Root 1 0 R /Info 7 0 R"
	if b.Locked {
		trailer += " /Encrypt <</Filter /Standard /V 2 /R 3 /Length 128 /P -4 /O <00> /U <00>>> /ID [<01> <01>]"
	}
	if !b.Packed {
		for i, o := range objects {
			put(i+1, o)
		}
		start := out.Len()
		fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
		for i := range objects {
			fmt.Fprintf(&out, "%010d 00000 n \n", at[i+1])
		}
		fmt.Fprintf(&out, "trailer\n<</Size %d %s>>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, trailer, start)
		return out.Bytes()
	}
	// The plain objects go into one packed stream, number 8, and the index
	// into another, number 9, with each row told as the change from the last.
	var index, body string
	var rows [][5]byte
	inside := map[int]int{}
	for i, o := range objects {
		if strings.Contains(o, "endstream") {
			put(i+1, o)
			continue
		}
		inside[i+1] = len(inside)
		index += fmt.Sprintf("%d %d ", i+1, len(body))
		body += o + " "
	}
	put(8, stream(fmt.Sprintf("/Type /ObjStm /N %d /First %d /Filter /FlateDecode", len(inside), len(index)), string(packed([]byte(index+body)))))
	start := out.Len()
	at[9] = start
	for num := 0; num <= 9; num++ {
		row := [5]byte{1, byte(at[num] >> 16), byte(at[num] >> 8), byte(at[num])}
		if i, ok := inside[num]; ok {
			row = [5]byte{2, 0, 0, 8, byte(i)}
		} else if num == 0 {
			row = [5]byte{}
		}
		rows = append(rows, row)
	}
	var table []byte
	last := [5]byte{}
	for _, r := range rows {
		table = append(table, 2) // each byte less the one above it
		for i := range r {
			table = append(table, r[i]-last[i])
		}
		last = r
	}
	put(9, stream("/Type /XRef /Size 10 /W [1 3 1] "+trailer+" /Filter /FlateDecode /DecodeParms <</Predictor 12 /Columns 5>>", string(packed(table))))
	fmt.Fprintf(&out, "startxref\n%d\n%%%%EOF\n", start)
	return out.Bytes()
}

// mobi is a Kindle file of the given version: 6 is mobi, 8 is azw3.
func mobi(b Book, version uint32) []byte {
	body := []byte("<html><head></head><body><h1>One</h1><p>" + text + "</p></body></html>")
	var exth bytes.Buffer
	count := uint32(0)
	add := func(kind uint32, v string) {
		if v == "" {
			return
		}
		count++
		_ = binary.Write(&exth, binary.BigEndian, []uint32{kind, uint32(8 + len(v))})
		exth.WriteString(v)
	}
	for _, a := range b.Authors {
		add(100, a)
	}
	add(101, b.Publisher)
	add(104, b.ISBN)
	add(113, b.ASIN)
	add(503, b.Title)
	add(524, b.Language)
	records := [][]byte{nil, body}
	if b.Cover {
		add(201, "\x00\x00\x00\x00")
		records = append(records, cover(b.Title))
	}
	records = append(records, []byte{0xE9, 0x8E, '\r', '\n'})
	for exth.Len()%4 != 0 {
		exth.WriteByte(0)
	}
	const header = 232
	rec := make([]byte, 16+header)
	u16 := func(at int, v uint16) { binary.BigEndian.PutUint16(rec[at:], v) }
	u32 := func(at int, v uint32) { binary.BigEndian.PutUint32(rec[at:], v) }
	u16(0, 1) // not packed
	u32(4, uint32(len(body)))
	u16(8, 1)
	u16(10, 4096)
	if b.Locked {
		u16(12, 2)
	}
	copy(rec[16:], "MOBI")
	u32(20, header)
	u32(24, 2)     // a book
	u32(28, 65001) // UTF-8
	u32(32, 1)
	u32(36, version)
	for at := 40; at < 80; at += 4 {
		u32(at, 0xFFFFFFFF)
	}
	u32(80, 2) // the first record that is not text
	full := 16 + header + 12 + exth.Len()
	u32(84, uint32(full))
	u32(88, uint32(len(b.Title)))
	u32(92, 9) // English
	u32(104, version)
	u32(108, 2)    // the first picture
	u32(128, 0x40) // there are tags
	u32(0xF4, 0xFFFFFFFF)
	rec = append(rec, "EXTH"...)
	rec = binary.BigEndian.AppendUint32(rec, uint32(12+exth.Len()))
	rec = binary.BigEndian.AppendUint32(rec, count)
	rec = append(rec, exth.Bytes()...)
	rec = append(append(rec, b.Title...), 0, 0, 0, 0)
	records[0] = rec

	var out bytes.Buffer
	name := make([]byte, 32)
	copy(name[:31], strings.ReplaceAll(b.Title, " ", "_"))
	out.Write(name)
	out.Write(make([]byte, 28)) // attributes, version and times
	out.WriteString("BOOKMOBI")
	_ = binary.Write(&out, binary.BigEndian, []uint32{uint32(2*len(records) - 1), 0})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(records)))
	at := out.Len() + 8*len(records) + 2
	for i, r := range records {
		_ = binary.Write(&out, binary.BigEndian, []uint32{uint32(at), uint32(2 * i)})
		at += len(r)
	}
	out.Write([]byte{0, 0})
	for _, r := range records {
		out.Write(r)
	}
	return out.Bytes()
}
