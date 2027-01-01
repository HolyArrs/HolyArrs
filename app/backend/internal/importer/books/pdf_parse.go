package books

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"strconv"
)

// Limits on the structure of a pdf.
const (
	maxPDFDepth   = 32      // objects inside objects
	maxPDFTables  = 64      // cross reference tables, one for each time it was saved
	maxPDFObjects = 1 << 20 // rows of those tables
	maxPDFObject  = 1 << 20 // the text of one object
)

var errPDF = errors.New("its structure is broken")

// The values of a pdf: nil, bool, float64, string (with its bytes as they
// are), pdfName, []any, pdfDict and pdfRef.
type (
	pdfName string
	pdfDict map[pdfName]any
	pdfRef  struct{ num, gen int }
	pdfWord string // a keyword such as obj or stream
)

// pdfLexer reads values from b.
type pdfLexer struct {
	b   []byte
	pos int
}

func pdfSpace(c byte) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func pdfDelim(c byte) bool { return bytes.IndexByte([]byte("()<>[]{}/%"), c) >= 0 }

func (l *pdfLexer) skip() {
	for l.pos < len(l.b) {
		switch c := l.b[l.pos]; {
		case pdfSpace(c):
			l.pos++
		case c == '%':
			for l.pos < len(l.b) && l.b[l.pos] != '\n' && l.b[l.pos] != '\r' {
				l.pos++
			}
		default:
			return
		}
	}
}

// value reads the next value. Closing brackets come back as a pdfWord.
func (l *pdfLexer) value(depth int) (any, error) {
	l.skip()
	if l.pos >= len(l.b) || depth > maxPDFDepth {
		return nil, errPDF
	}
	switch c := l.b[l.pos]; {
	case c == '/':
		l.pos++
		return pdfName(l.name()), nil
	case c == '(':
		return l.literal()
	case c == '<' && l.pos+1 < len(l.b) && l.b[l.pos+1] == '<':
		l.pos += 2
		return l.dict(depth)
	case c == '<':
		return l.hex()
	case c == '[':
		l.pos++
		var out []any
		for {
			v, err := l.value(depth + 1)
			if err != nil {
				return nil, err
			}
			if v == pdfWord("]") {
				return out, nil
			}
			out = l.push(out, v)
		}
	case c == ']' || c == '{' || c == '}' || c == ')':
		l.pos++
		return pdfWord(c), nil
	case c == '>':
		l.pos++
		if l.pos < len(l.b) && l.b[l.pos] == '>' {
			l.pos++
		}
		return pdfWord(">>"), nil
	}
	start := l.pos
	for l.pos < len(l.b) && !pdfSpace(l.b[l.pos]) && !pdfDelim(l.b[l.pos]) {
		l.pos++
	}
	word := string(l.b[start:l.pos])
	if f, err := strconv.ParseFloat(word, 64); err == nil {
		return f, nil
	}
	switch word {
	case "null":
		return nil, nil
	case "true", "false":
		return word == "true", nil
	}
	return pdfWord(word), nil
}

// push adds a value to a list; "12 0 R" becomes one reference.
func (l *pdfLexer) push(list []any, v any) []any {
	if v == pdfWord("R") && len(list) >= 2 {
		num, ok1 := list[len(list)-2].(float64)
		gen, ok2 := list[len(list)-1].(float64)
		if ok1 && ok2 && num >= 0 && num < 1<<31 && gen >= 0 && gen < 1<<16 {
			return append(list[:len(list)-2], pdfRef{int(num), int(gen)})
		}
	}
	return append(list, v)
}

func (l *pdfLexer) dict(depth int) (any, error) {
	var list []any
	for {
		v, err := l.value(depth + 1)
		if err != nil {
			return nil, err
		}
		if v == pdfWord(">>") {
			break
		}
		list = l.push(list, v)
	}
	out := pdfDict{}
	for i := 0; i+1 < len(list); i += 2 {
		if k, ok := list[i].(pdfName); ok {
			out[k] = list[i+1]
		}
	}
	return out, nil
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func (l *pdfLexer) name() string {
	var out []byte
	for l.pos < len(l.b) && !pdfSpace(l.b[l.pos]) && !pdfDelim(l.b[l.pos]) {
		c := l.b[l.pos]
		if c == '#' && l.pos+2 < len(l.b) && unhex(l.b[l.pos+1]) >= 0 && unhex(l.b[l.pos+2]) >= 0 {
			c = byte(unhex(l.b[l.pos+1])<<4 | unhex(l.b[l.pos+2]))
			l.pos += 2
		}
		out = append(out, c)
		l.pos++
	}
	return string(out)
}

func (l *pdfLexer) hex() (any, error) {
	var out []byte
	half := -1
	for l.pos++; l.pos < len(l.b); l.pos++ {
		c := l.b[l.pos]
		if c == '>' {
			l.pos++
			if half >= 0 {
				out = append(out, byte(half<<4))
			}
			return string(out), nil
		}
		v := unhex(c)
		switch {
		case v < 0:
		case half < 0:
			half = v
		default:
			out = append(out, byte(half<<4|v))
			half = -1
		}
	}
	return nil, errPDF
}

func (l *pdfLexer) literal() (any, error) {
	var out []byte
	open := 0
	for ; l.pos < len(l.b); l.pos++ {
		c := l.b[l.pos]
		switch c {
		case '(':
			if open++; open == 1 {
				continue
			}
		case ')':
			if open--; open == 0 {
				l.pos++
				return string(out), nil
			}
		case '\\':
			if l.pos++; l.pos >= len(l.b) {
				return nil, errPDF
			}
			c = l.b[l.pos]
			switch c {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b', 'f':
				c = ' '
			case '\r', '\n': // the line goes on
				if c == '\r' && l.pos+1 < len(l.b) && l.b[l.pos+1] == '\n' {
					l.pos++
				}
				continue
			case '0', '1', '2', '3', '4', '5', '6', '7':
				n := 0
				for i := 0; i < 3 && l.pos < len(l.b) && l.b[l.pos] >= '0' && l.b[l.pos] <= '7'; i++ {
					n = n<<3 | int(l.b[l.pos]-'0')
					l.pos++
				}
				l.pos--
				c = byte(n)
			}
		}
		out = append(out, c)
	}
	return nil, errPDF
}

// pdfRow says where an object is: at an offset, or number index in the object
// stream in.
type pdfRow struct {
	at        int64
	in, index int
}

// pdfFile is an open pdf.
type pdfFile struct {
	r       *budget
	size    int64
	shift   int64 // bytes before the header, which offsets do not count
	rows    map[int]pdfRow
	trailer pdfDict
	streams map[int][]byte // unpacked object streams
	depth   int            // objects being read to read another
}

// window reads up to n bytes at off.
func (p *pdfFile) window(off, n int64) ([]byte, error) {
	if off < 0 || off >= p.size {
		return nil, errPDF
	}
	return p.r.part(off, min(n, p.size-off), maxPDFObject)
}

// open finds the cross reference tables, newest first.
func (p *pdfFile) open() error {
	tail, err := p.window(max(0, p.size-2048), 2048)
	if err != nil {
		return err
	}
	i := bytes.LastIndex(tail, []byte("startxref"))
	if i < 0 {
		return errPDF
	}
	l := &pdfLexer{b: tail, pos: i + len("startxref")}
	v, _ := l.value(0)
	at, ok := v.(float64)
	seen := map[int64]bool{}
	next := []float64{at}
	for ok && len(next) > 0 {
		off := int64(next[0]) + p.shift
		next = next[1:]
		if seen[off] || len(seen) >= maxPDFTables {
			continue
		}
		seen[off] = true
		d, err := p.table(off)
		if err != nil {
			return err
		}
		if p.trailer == nil {
			p.trailer = d
		}
		for _, k := range []pdfName{"XRefStm", "Prev"} {
			if f, ok := d[k].(float64); ok {
				next = append(next, f)
			}
		}
	}
	if p.trailer["Root"] == nil {
		return errPDF
	}
	return nil
}

func (p *pdfFile) add(num int, row pdfRow) error {
	if _, newer := p.rows[num]; newer {
		return nil
	}
	if len(p.rows) >= maxPDFObjects {
		return errBudget
	}
	p.rows[num] = row
	return nil
}

// table reads one cross reference table and its trailer, in either form.
func (p *pdfFile) table(off int64) (pdfDict, error) {
	b, err := p.window(off, 64)
	if err != nil {
		return nil, err
	}
	l := &pdfLexer{b: b}
	l.skip()
	if !bytes.HasPrefix(b[l.pos:], []byte("xref")) {
		return p.streamTable(off)
	}
	off += int64(l.pos) + 4
	for {
		if b, err = p.window(off, 64); err != nil {
			return nil, err
		}
		l = &pdfLexer{b: b}
		first, _ := l.value(0)
		if first == pdfWord("trailer") {
			d, _, err := p.dictAt(off + int64(l.pos))
			return d, err
		}
		count, _ := l.value(0)
		start, ok1 := first.(float64)
		n, ok2 := count.(float64)
		if !ok1 || !ok2 || start < 0 || n < 0 || start+n > 1<<31-1 {
			return nil, errPDF
		}
		l.skip()
		off += int64(l.pos)
		if int64(n)*18 > p.size-off {
			return nil, errPDF
		}
		// A row is an offset, a generation and n (used) or f (free). Its length
		// is fixed, but some writers leave out a space.
		for i := 0; i < int(n); {
			b, err := p.window(off, 64<<10)
			if err != nil {
				return nil, err
			}
			l := &pdfLexer{b: b}
			for ; i < int(n) && (len(b)-l.pos > 64 || off+int64(len(b)) == p.size); i++ {
				at, _ := l.value(0)
				_, _ = l.value(0)
				used, err := l.value(0)
				where, ok := at.(float64)
				if !ok || err != nil || used != pdfWord("n") && used != pdfWord("f") {
					return nil, errPDF
				}
				if used == pdfWord("n") {
					if err := p.add(int(start)+i, pdfRow{at: int64(where) + p.shift, in: -1}); err != nil {
						return nil, err
					}
				}
			}
			off += int64(l.pos)
		}
	}
}

// dictAt reads the dictionary at off, and where it ends.
func (p *pdfFile) dictAt(off int64) (pdfDict, int64, error) {
	for n := int64(4 << 10); ; n *= 16 {
		b, err := p.window(off, n)
		if err != nil {
			return nil, 0, err
		}
		l := &pdfLexer{b: b}
		v, err := l.value(0)
		if d, ok := v.(pdfDict); ok && err == nil {
			return d, off + int64(l.pos), nil
		}
		if err == nil || int64(len(b)) < n || n*16 > maxPDFObject {
			return nil, 0, errPDF
		}
	}
}

// objectAt reads the object with its number at off: its value, and for a
// stream where its bytes start.
func (p *pdfFile) objectAt(off int64) (v any, stream int64, err error) {
	for n := int64(4 << 10); ; n *= 16 {
		b, err := p.window(off, n)
		if err != nil {
			return nil, 0, err
		}
		l := &pdfLexer{b: b}
		_, _ = l.value(0)
		_, _ = l.value(0)
		if w, err := l.value(0); err != nil || w != pdfWord("obj") {
			return nil, 0, errPDF
		}
		v, err := l.value(0)
		if err == nil {
			if w, _ := l.value(0); w == pdfWord("stream") {
				if l.pos < len(b) && b[l.pos] == '\r' {
					l.pos++
				}
				return v, off + int64(l.pos) + 1, nil
			}
			return v, 0, nil
		}
		if int64(len(b)) < n || n*16 > maxPDFObject {
			return nil, 0, errPDF
		}
	}
}

func (p *pdfFile) streamTable(off int64) (pdfDict, error) {
	v, at, err := p.objectAt(off)
	if err != nil {
		return nil, err
	}
	d, ok := v.(pdfDict)
	if !ok || at == 0 || d["Type"] != pdfName("XRef") {
		return nil, errPDF
	}
	b, err := p.unpack(d, at)
	if err != nil {
		return nil, err
	}
	var w [3]int
	widths, _ := d["W"].([]any)
	for i := range w {
		if i < len(widths) {
			f, _ := widths[i].(float64)
			w[i] = int(f)
		}
		if w[i] < 0 || w[i] > 8 {
			return nil, errPDF
		}
	}
	row := w[0] + w[1] + w[2]
	if row == 0 {
		return nil, errPDF
	}
	field := func(b []byte) (n int64) {
		for _, c := range b {
			n = n<<8 | int64(c)
		}
		return n
	}
	index, _ := d["Index"].([]any)
	if len(index) == 0 {
		index = []any{float64(0), d["Size"]}
	}
	for ; len(index) >= 2; index = index[2:] {
		start, ok1 := index[0].(float64)
		n, ok2 := index[1].(float64)
		if !ok1 || !ok2 || start < 0 || n < 0 || start+n > 1<<31-1 {
			return nil, errPDF
		}
		for i := 0; i < int(n) && len(b) >= row; i++ {
			kind := int64(1)
			if w[0] > 0 {
				kind = field(b[:w[0]])
			}
			x, y := field(b[w[0]:w[0]+w[1]]), field(b[w[0]+w[1]:row])
			b = b[row:]
			switch {
			case kind == 1:
				err = p.add(int(start)+i, pdfRow{at: x + p.shift, in: -1})
			case kind == 2 && x >= 0 && x < 1<<31 && y >= 0 && y < 1<<31:
				err = p.add(int(start)+i, pdfRow{in: int(x), index: int(y)})
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return d, nil
}

// unpack reads the bytes of a stream, unpacked when they are packed the usual way.
func (p *pdfFile) unpack(d pdfDict, at int64) ([]byte, error) {
	length, ok := p.get(d["Length"]).(float64)
	if !ok || length < 0 || int64(length) > p.size-at {
		return nil, errPDF
	}
	raw, err := p.r.part(at, int64(length), maxText)
	if err != nil {
		return nil, err
	}
	filter, params := p.get(d["Filter"]), p.get(d["DecodeParms"])
	if list, ok := filter.([]any); ok {
		if len(list) > 1 {
			return nil, errPDF
		}
		if filter = nil; len(list) == 1 {
			filter = list[0]
		}
		if list, ok := params.([]any); ok && len(list) == 1 {
			params = p.get(list[0])
		}
	}
	switch filter {
	case nil:
		return raw, nil
	case pdfName("FlateDecode"):
	default:
		return nil, errPDF
	}
	z, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, errPDF
	}
	out, err := io.ReadAll(io.LimitReader(z, maxText+1))
	if len(out) > maxText {
		return nil, errBudget
	}
	if err != nil {
		return nil, errPDF
	}
	how, _ := params.(pdfDict)
	return unpredict(out, how)
}

// unpredict undoes the row filters of png, which tables are packed with.
func unpredict(b []byte, how pdfDict) ([]byte, error) {
	kind, _ := how["Predictor"].(float64)
	if kind < 10 {
		return b, nil
	}
	cols := 1
	if f, ok := how["Columns"].(float64); ok && f >= 1 && f < 1<<16 {
		cols = int(f)
	}
	if f, ok := how["Colors"].(float64); ok && f != 1 {
		return nil, errPDF
	}
	if f, ok := how["BitsPerComponent"].(float64); ok && f != 8 {
		return nil, errPDF
	}
	out := make([]byte, 0, len(b))
	above := make([]byte, cols)
	for ; len(b) > cols; b = b[cols+1:] {
		row := b[1 : cols+1]
		for i := range row {
			var left, corner byte
			if i > 0 {
				left, corner = row[i-1], above[i-1]
			}
			switch b[0] {
			case 1:
				row[i] += left
			case 2:
				row[i] += above[i]
			case 3:
				row[i] += byte((int(left) + int(above[i])) / 2)
			case 4:
				row[i] += paeth(int(left), int(above[i]), int(corner))
			}
		}
		out, above = append(out, row...), row
	}
	return out, nil
}

func paeth(a, b, c int) byte {
	near := func(x int) int { return max(a+b-c-x, x-(a+b-c)) }
	switch {
	case near(a) <= near(b) && near(a) <= near(c):
		return byte(a)
	case near(b) <= near(c):
		return byte(b)
	}
	return byte(c)
}

// get follows a reference to its value; nil when there is none. A few steps
// are enough: a reference to a reference is already unusual.
func (p *pdfFile) get(v any) any {
	for range 4 {
		ref, ok := v.(pdfRef)
		if !ok {
			return v
		}
		v, _, _ = p.object(ref.num)
	}
	return nil
}

func (p *pdfFile) object(num int) (any, int64, error) {
	row, ok := p.rows[num]
	if !ok {
		return nil, 0, nil
	}
	if p.depth >= 8 {
		return nil, 0, errPDF
	}
	p.depth++
	defer func() { p.depth-- }()
	if row.in < 0 {
		return p.objectAt(row.at)
	}
	holder, ok := p.rows[row.in]
	if !ok || holder.in >= 0 { // an object stream is never inside another
		return nil, 0, errPDF
	}
	v, at, err := p.objectAt(holder.at)
	d, ok := v.(pdfDict)
	if err != nil || !ok || at == 0 {
		return nil, 0, errPDF
	}
	b, ok := p.streams[row.in]
	if !ok {
		if b, err = p.unpack(d, at); err != nil {
			return nil, 0, err
		}
		if len(p.streams) < 8 {
			p.streams[row.in] = b
		}
	}
	first, _ := d["First"].(float64)
	l := &pdfLexer{b: b}
	for i := 0; i <= row.index; i++ {
		n, err1 := l.value(0)
		off, err2 := l.value(0)
		if err1 != nil || err2 != nil {
			return nil, 0, errPDF
		}
		if n, _ := n.(float64); int(n) != num {
			continue
		}
		o, _ := off.(float64)
		if at := int(first + o); at >= 0 && at < len(b) {
			v, err := (&pdfLexer{b: b, pos: at}).value(0)
			return v, 0, err
		}
		break
	}
	return nil, 0, errPDF
}
