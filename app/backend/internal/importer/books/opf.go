package books

import (
	"bytes"
	"encoding/xml"
	"io"
	"slices"
	"strings"

	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding/unicode"
)

const (
	maxNesting = 64    // how deep xml elements may lie in each other
	maxMetas   = 2000  // metadata elements kept
	maxListed  = 50000 // files of an epub kept
)

// element is one xml element without its namespace, with the text in it.
type element struct {
	name string
	attr map[string]string // by name without prefix
	text string
	path []string // the names around it, outermost first
}

func (e element) within(name string) bool { return slices.Contains(e.path, name) }

// walkXML calls fn for each element when it ends. Entities a file defines for
// itself are not expanded, and nothing it points to is fetched.
func walkXML(b []byte, fn func(element)) error {
	utf16 := bytes.HasPrefix(b, []byte{0xFE, 0xFF}) || bytes.HasPrefix(b, []byte{0xFF, 0xFE})
	if utf16 {
		b, _ = unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder().Bytes(b)
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		if utf16 {
			return in, nil
		}
		return charset.NewReaderLabel(label, in)
	}
	var open []element
	var path []string
	end := func() {
		el := open[len(open)-1]
		open, path = open[:len(open)-1], path[:len(path)-1]
		el.path = path
		fn(el)
	}
	for {
		t, err := d.RawToken()
		if err == io.EOF && len(open) == 0 {
			return nil
		}
		if err != nil {
			return refuse(Damaged, "its book details cannot be read")
		}
		switch t := t.(type) {
		case xml.StartElement:
			if len(open) >= maxNesting {
				return refuse(PastLimit, "its book details are nested too deep")
			}
			el := element{name: t.Name.Local, attr: make(map[string]string, len(t.Attr))}
			for _, a := range t.Attr {
				el.attr[a.Name.Local] = a.Value
			}
			open, path = append(open, el), append(path, el.name)
		case xml.EndElement:
			// An end without a start is skipped; one that skips others ends them.
			if i := slices.Index(path, t.Name.Local); i >= 0 {
				for len(open) > i+1 && path[len(path)-1] != t.Name.Local {
					end()
				}
				end()
			}
		case xml.CharData:
			if n := len(open); n > 0 && len(open[n-1].text) < 4096 {
				open[n-1].text += string(t[:min(len(t), 4096)])
			}
		}
	}
}

// rootFile is the package document container.xml names.
func rootFile(b []byte) string {
	name := ""
	_ = walkXML(b, func(e element) {
		if e.name == "rootfile" && name == "" {
			name = inside("", e.attr["full-path"])
		}
	})
	return name
}

// opf is the part of a package document that is read.
type opf struct {
	metas   []element
	refines map[string]map[string]string // element id, property, value
	items   map[string]opfItem
	spine   []string
	guide   string // the cover page or picture an old epub names
}

type opfItem struct{ href, kind, properties string }

func parseOPF(b []byte) (opf, error) {
	p := opf{refines: map[string]map[string]string{}, items: map[string]opfItem{}}
	seen := false
	err := walkXML(b, func(e element) {
		switch {
		case e.name == "package":
			seen = true
		case e.name == "item" && e.within("manifest") && len(p.items) < maxListed:
			p.items[e.attr["id"]] = opfItem{e.attr["href"], e.attr["media-type"], e.attr["properties"]}
		case e.name == "itemref" && e.within("spine") && len(p.spine) < maxListed:
			p.spine = append(p.spine, e.attr["idref"])
		case e.name == "reference" && lower(e.attr["type"]) == "cover":
			p.guide = e.attr["href"]
		case e.within("metadata") && len(p.metas) < maxMetas:
			if id := strings.TrimPrefix(e.attr["refines"], "#"); id != "" && e.name == "meta" {
				if p.refines[id] == nil {
					p.refines[id] = map[string]string{}
				}
				p.refines[id][e.attr["property"]] = clean(e.text)
			}
			p.metas = append(p.metas, e)
		}
	})
	if err != nil {
		return p, err
	}
	if !seen {
		return p, refuse(Damaged, "its book details file is cut short")
	}
	return p, nil
}

// refined is what an element says about itself: an attribute, as epub 2 has
// it, or a meta element that points at it, as epub 3 does.
func (p opf) refined(e element, name string) string {
	if v := e.attr[name]; v != "" {
		return clean(v)
	}
	if id := e.attr["id"]; id != "" {
		return p.refines[id][name]
	}
	return ""
}

func (p opf) hints() Hints {
	var h Hints
	named := map[string]string{} // meta name=... content=..., as epub 2 and calibre write
	for _, e := range p.metas {
		if e.name == "meta" && e.attr["name"] != "" && named[e.attr["name"]] == "" {
			named[e.attr["name"]] = clean(e.attr["content"])
		}
	}
	for _, e := range p.metas {
		v, field := clean(e.text), "dc:"+e.name
		if v == "" {
			continue
		}
		switch e.name {
		case "title":
			switch p.refined(e, "title-type") {
			case "subtitle":
				h.Subtitles = addHint(h.Subtitles, v, FromTag, field)
			case "collection", "short", "edition":
			default:
				h.title(v, FromTag, field)
			}
		case "creator", "contributor":
			switch role := lower(p.refined(e, "role")); {
			case role == "nrt":
				h.Narrators = addPeople(h.Narrators, v, FromTag, field)
			case role == "aut" || role == "" && e.name == "creator":
				h.Authors = addPeople(h.Authors, v, FromTag, field)
			}
		case "identifier":
			h.identifier(v, e.attr["scheme"], field)
		case "language":
			h.language(v, field)
		case "publisher":
			h.Publishers = addHint(h.Publishers, v, FromTag, field)
		case "meta":
			if e.attr["property"] == "belongs-to-collection" {
				if kind := p.refined(e, "collection-type"); kind == "" || kind == "series" {
					h.series(v, p.refined(e, "group-position"), FromTag, "belongs-to-collection")
				}
			}
		}
	}
	h.series(named["calibre:series"], named["calibre:series_index"], FromTag, "calibre:series")
	return h
}

// covers are the addresses the cover picture may be at, the surest first.
func (p opf) covers() []string {
	var out []string
	for _, i := range p.items {
		if slices.Contains(strings.Fields(i.properties), "cover-image") {
			out = append(out, i.href)
		}
	}
	slices.Sort(out)
	for _, e := range p.metas {
		if e.name == "meta" && e.attr["name"] == "cover" {
			if i, ok := p.items[e.attr["content"]]; ok {
				out = append(out, i.href)
			}
		}
	}
	if i, ok := p.items["cover-image"]; ok {
		out = append(out, i.href)
	}
	return append(out, p.guide)[:min(len(out)+1, 4)]
}
