package tags

import (
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf16"
)

// Limits on what is read of a book file's tags.
const (
	maxBookTag    = 16 << 20 // an ID3v2 tag, or one MP4 cover
	maxBookFrames = 8192     // ID3v2 frames looked at
	maxItems      = 512      // tag values kept
	maxChapters   = 4096
	mp3Samples    = 8 // places at which the bitrate of an MP3 without a frame count is read
)

// ErrCutShort says an MP3 file holds less audio than its own header counts.
var ErrCutShort = errors.New("the audio is cut short")

// Book is everything the tags of an audiobook file say.
type Book struct {
	Items       []Item
	Track, Disc int
	Picture     *Picture
	Chapters    []Chapter
}

// Item is one tag value, under the name the file has for it: TALB,
// TXXX:SERIES, ©nam, ASIN.
type Item struct{ Name, Value string }

// Picture is an embedded cover.
type Picture struct {
	MIME string // "" when the tag does not say
	Data []byte
}

// Chapter is a named place in the audio.
type Chapter struct {
	Title   string
	StartMS int
}

func (b *Book) add(name string, values ...string) {
	for _, v := range values {
		if v = Clean(v); v != "" && len(b.Items) < maxItems {
			b.Items = append(b.Items, Item{Clean(name), v})
		}
	}
}

// ReadBook reads the tags of an MP3 or MP4 (.m4b) file. A file without any
// gives an empty Book.
func ReadBook(r io.ReadSeeker) (Book, error) {
	var b Book
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return b, err
	}
	var h [8]byte
	if _, err := io.ReadFull(r, h[:4]); err != nil {
		return b, ErrNoTags
	}
	if string(h[:3]) == "ID3" {
		b.id3(r, h[3])
		return b, nil
	}
	if _, err := io.ReadFull(r, h[4:]); err == nil && string(h[4:]) == "ftyp" {
		b.mp4(&mp4{r: r})
	}
	return b, nil
}

func (b *Book) id3(r io.Reader, ver byte) {
	front := false
	_ = id3Frames(r, ver, maxBookTag, true, func(id string, body []byte) {
		if len(body) < 2 {
			return
		}
		switch {
		case id == "TXXX" || id == "TXX":
			if v := id3Texts(body); len(v) > 1 {
				b.add("TXXX:"+Clean(v[0]), v[1:]...)
			}
		case id == "APIC" || id == "PIC":
			p, kind, ok := id3Picture(id, body)
			if ok && (b.Picture == nil || kind == 3 && !front) {
				b.Picture, front = p, kind == 3
			}
		case id == "CHAP" && len(b.Chapters) < maxChapters:
			if c, ok := id3Chapter(ver, body); ok {
				b.Chapters = append(b.Chapters, c)
			}
		case id == "TRCK" || id == "TRK":
			b.Track = number(id3Text(body))
		case id == "TPOS" || id == "TPA":
			b.Disc = number(id3Text(body))
		case id[0] == 'T' || id == "MVNM" || id == "MVIN" || id == "GRP1":
			b.add(id, id3Texts(body)...)
		}
	})
}

// id3Texts decodes all values of a text frame's body. They have a NUL between
// them; ID3v2.4 names several people that way, and some taggers do in 2.3 too.
func id3Texts(b []byte) []string {
	enc, rest := b[0], b[1:]
	step := 1
	if enc == 1 || enc == 2 {
		step = 2
	}
	var out []string
	mark := []byte{enc}
	for at := 0; len(out) < maxItems && at <= len(rest); {
		end := at
		for end+step <= len(rest) && (rest[end] != 0 || rest[end+step-1] != 0) {
			end += step
		}
		v := rest[at:min(end, len(rest))]
		if enc == 1 && len(v) >= 2 && (v[0] == 0xFF && v[1] == 0xFE || v[0] == 0xFE && v[1] == 0xFF) {
			mark, v = []byte{enc, v[0], v[1]}, v[2:] // it may stand before the first value only
		}
		out = append(out, id3Text(append(slices.Clone(mark), v...)))
		at = end + step
	}
	return out
}

// id3Picture reads an APIC (or v2.2 PIC) body and its kind; 3 is the front cover.
func id3Picture(id string, b []byte) (p *Picture, kind byte, ok bool) {
	enc, b := b[0], b[1:]
	mime := ""
	if id == "PIC" {
		if len(b) < 4 {
			return nil, 0, false
		}
		b = b[3:]
	} else {
		i := strings.IndexByte(string(b[:min(len(b), 64)]), 0)
		if i < 0 {
			return nil, 0, false
		}
		mime, b = Clean(string(b[:i])), b[i+1:]
	}
	if len(b) < 2 {
		return nil, 0, false
	}
	kind, b = b[0], b[1:]
	step := 1
	if enc == 1 || enc == 2 {
		step = 2
	}
	for i := 0; i+step <= len(b) && i < maxValueBytes; i += step { // the description
		if b[i] == 0 && b[i+step-1] == 0 {
			b = b[i+step:]
			return &Picture{MIME: mime, Data: b}, kind, len(b) > 0
		}
	}
	return nil, 0, false
}

// id3Chapter reads a CHAP body: an id, a NUL, start and end in milliseconds,
// two byte offsets, then frames of its own, of which TIT2 is its title.
func id3Chapter(ver byte, b []byte) (Chapter, bool) {
	i := strings.IndexByte(string(b[:min(len(b), 256)]), 0)
	if i < 0 || len(b) < i+17 {
		return Chapter{}, false
	}
	b = b[i+1:]
	c := Chapter{StartMS: int(binary.BigEndian.Uint32(b[:4]) & (1<<31 - 1))}
	for b = b[16:]; len(b) >= 10; {
		size := int(binary.BigEndian.Uint32(b[4:8]))
		if ver == 4 {
			size, _ = syncsafe(b[4:8])
		}
		if size < 0 || size > len(b)-10 {
			break
		}
		if string(b[:4]) == "TIT2" && size > 0 {
			c.Title = Clean(id3Text(b[10 : 10+size]))
			break
		}
		b = b[10+size:]
	}
	return c, true
}

func (b *Book) mp4(m *mp4) {
	var tracks []mp4Trak
	m.lists(func(kind string, body, end int64) {
		switch kind {
		case "chpl":
			b.Chapters = m.chapterList(body, end)
		case "trak":
			if len(tracks) < 64 {
				tracks = append(tracks, m.trak(body, end))
			}
		}
	}, func(keys []string, body, end int64) {
		m.items(keys, body, end, func(name string, typ byte, at, stop int64, _ bool) {
			if name == "covr" {
				if v, ok := m.read(at, stop, maxBookTag); ok && len(v) > 0 && b.Picture == nil {
					b.Picture = &Picture{MIME: map[byte]string{13: "image/jpeg", 14: "image/png"}[typ], Data: v}
				}
				return
			}
			v, ok := m.raw(at, stop)
			if !ok {
				return
			}
			switch name {
			case "trkn", "disk":
				if len(v) >= 4 && typ == 0 {
					n := int(binary.BigEndian.Uint16(v[2:4]))
					if name == "disk" {
						b.Disc = n
					} else {
						b.Track = n
					}
				}
				return
			case "track":
				b.Track = number(string(v))
				return
			case "disc":
				b.Disc = number(string(v))
				return
			case "\xa9mvi", "\xa9mvc":
				typ = 21
			}
			if s, ok := itemText(typ, v); ok {
				b.add(strings.ReplaceAll(name, "\xa9", "©"), s)
			}
		})
	})
	if len(b.Chapters) == 0 {
		b.Chapters = m.chapterTrack(tracks)
	}
}

// chapterList reads a chpl box: a version, a count, then for each chapter its
// start in units of 100 nanoseconds and its title.
func (m *mp4) chapterList(body, end int64) []Chapter {
	b, ok := m.read(body, end, 1<<20)
	if !ok || len(b) < 5 {
		return nil
	}
	if b[0] > 0 {
		b = b[min(4, len(b)):] // four reserved bytes
	}
	if len(b) < 5 {
		return nil
	}
	n := int(b[4])
	b = b[5:]
	var out []Chapter
	for len(out) < n && len(b) >= 9 {
		start, size := binary.BigEndian.Uint64(b[:8]), int(b[8])
		if size > len(b)-9 || start > 1<<44 {
			break
		}
		out = append(out, Chapter{Title: Clean(string(b[9 : 9+size])), StartMS: int(start / 10_000)})
		b = b[9+size:]
	}
	return out
}

// mp4Trak is what finding a chapter track needs of a track.
type mp4Trak struct {
	id, scale uint32
	handler   string
	chapters  uint32 // the id of the track that holds this one's chapters
	tables    map[string][2]int64
}

func (m *mp4) trak(body, end int64) mp4Trak {
	t := mp4Trak{tables: map[string][2]int64{}}
	// versioned reads a number that a version 1 box holds 8 bytes later.
	versioned := func(body int64, at int) uint32 {
		b, ok := m.raw(body, body+int64(at)+12)
		if !ok {
			return 0
		}
		if b[0] == 1 {
			at += 8
		}
		return binary.BigEndian.Uint32(b[at:])
	}
	var in func(string, int64, int64) bool
	in = func(kind string, body, end int64) bool {
		switch kind {
		case "tkhd":
			t.id = versioned(body, 12)
		case "mdhd":
			t.scale = versioned(body, 12)
		case "hdlr":
			if b, ok := m.raw(body, body+12); ok {
				t.handler = string(b[8:12])
			}
		case "chap":
			if b, ok := m.raw(body, body+4); ok {
				t.chapters = binary.BigEndian.Uint32(b)
			}
		case "mdia", "minf", "stbl", "tref":
			m.walk(body, end, in)
		case "stts", "stsz", "stsc", "stco", "co64":
			t.tables[kind] = [2]int64{body, end}
		}
		return false
	}
	m.walk(body, end, in)
	return t
}

// table reads the 32-bit numbers of a sample table after its version and
// flags, at most enough for maxChapters rows of four.
func (m *mp4) table(t mp4Trak, kind string) []uint32 {
	at, ok := t.tables[kind]
	if !ok {
		return nil
	}
	b, _ := m.read(at[0], min(at[1], at[0]+4+maxChapters*16), 4+maxChapters*16)
	var out []uint32
	for i := 4; i+4 <= len(b); i += 4 {
		out = append(out, binary.BigEndian.Uint32(b[i:]))
	}
	return out
}

// chapterTrack reads the chapters of a file that keeps them the QuickTime
// way: a text track, named by the audio track, with one sample a chapter.
func (m *mp4) chapterTrack(tracks []mp4Trak) []Chapter {
	var text *mp4Trak
	for _, audio := range tracks {
		for i := range tracks {
			if audio.handler == "soun" && audio.chapters != 0 && tracks[i].id == audio.chapters && tracks[i].handler == "text" {
				text = &tracks[i]
			}
		}
	}
	if text == nil || text.scale == 0 {
		return nil
	}
	starts, sizes, runs := m.table(*text, "stts"), m.table(*text, "stsz"), m.table(*text, "stsc")
	chunks, wide := m.table(*text, "stco"), false
	if chunks == nil {
		chunks, wide = m.table(*text, "co64"), true
	}
	if len(starts) < 1 || len(sizes) < 2 || len(runs) < 4 || len(chunks) < 1 {
		return nil
	}
	starts, runs, chunks = starts[1:], runs[1:], chunks[1:] // the counts
	var out []Chapter
	total, clock, left := min(int(sizes[1]), maxChapters), uint64(0), uint32(0)
	for chunk := 0; len(out) < total; chunk++ {
		var pos int64
		switch {
		case !wide && chunk < len(chunks):
			pos = int64(chunks[chunk])
		case wide && chunk*2+1 < len(chunks) && chunks[chunk*2] < 1<<30:
			pos = int64(chunks[chunk*2])<<32 | int64(chunks[chunk*2+1])
		default:
			return out
		}
		for len(runs) >= 6 && int64(runs[3]) <= int64(chunk)+1 {
			runs = runs[3:]
		}
		if runs[1] == 0 {
			return out
		}
		for i := uint32(0); i < runs[1] && len(out) < total; i++ {
			size := sizes[0]
			if size == 0 {
				if len(out)+2 >= len(sizes) {
					return out
				}
				size = sizes[len(out)+2]
			}
			out = append(out, Chapter{Title: m.chapterTitle(pos, size), StartMS: int(clock * 1000 / uint64(text.scale))})
			pos += int64(size)
			for left == 0 { // the next run of equal lengths
				if len(starts) < 2 {
					return out
				}
				if left = starts[0]; left == 0 {
					starts = starts[2:]
				}
			}
			clock += uint64(starts[1])
			if clock/uint64(text.scale) > 1<<21 { // over 500 hours
				return out
			}
			if left--; left == 0 {
				starts = starts[2:]
			}
		}
	}
	return out
}

// chapterTitle reads a text sample: a length, then UTF-8, or UTF-16 with a
// byte order mark.
func (m *mp4) chapterTitle(pos int64, size uint32) string {
	b, ok := m.raw(pos, pos+int64(min(size, maxValueBytes)))
	if !ok || len(b) < 2 {
		return ""
	}
	n := int(binary.BigEndian.Uint16(b))
	b = b[2:]
	b = b[:min(n, len(b))]
	if len(b) >= 2 && (b[0] == 0xFE && b[1] == 0xFF || b[0] == 0xFF && b[1] == 0xFE) {
		order := binary.ByteOrder(binary.BigEndian)
		if b[0] == 0xFF {
			order = binary.LittleEndian
		}
		u := make([]uint16, 0, len(b)/2)
		for b = b[2:]; len(b) >= 2; b = b[2:] {
			u = append(u, order.Uint16(b))
		}
		return Clean(string(utf16.Decode(u)))
	}
	return Clean(string(b))
}

// MP3 is what the frames of an MP3 file say.
type MP3 struct {
	LengthMS int // 0 when it cannot be told
	Channels int
}

// ReadMP3 reads the frames of an MP3 file of size bytes. Unlike Length it does
// not trust one bitrate: when the first frame does not count the others, the
// bitrate is read at several places, and a changing one gives no length. It
// returns ErrNoAudio when the file holds no MP3 frames, and ErrCutShort when
// it ends before the audio its header counts.
func ReadMP3(r io.ReaderAt, size int64) (MP3, error) {
	b, err := head(r, 0)
	if err != nil {
		return MP3{}, err
	}
	start := int64(0)
	if len(b) >= 10 && string(b[:3]) == "ID3" {
		n, ok := syncsafe(b[6:10])
		if !ok {
			return MP3{}, ErrNoAudio
		}
		if start = int64(n) + 10; b[5]&0x10 != 0 {
			start += 10 // a footer
		}
		if b, err = head(r, start); err != nil {
			return MP3{}, err
		}
	}
	at, first, frames, counted, ok := firstFrame(b)
	if !ok {
		return MP3{}, ErrNoAudio
	}
	start += int64(at)
	out := MP3{Channels: first.channels}
	if frames > 0 {
		out.LengthMS = first.length(frames)
		// Writers count the header frame or leave it out, so a little less is whole.
		if audio := size - start; counted > audio+audio/100+4096 {
			return out, ErrCutShort
		}
		return out, nil
	}
	for i := int64(1); i < mp3Samples; i++ {
		b := make([]byte, 8<<10)
		n, err := r.ReadAt(b, start+(size-start)/mp3Samples*i)
		if err != nil && !errors.Is(err, io.EOF) {
			return MP3{}, err
		}
		if kbps := bitrateIn(b[:n], first.rate); kbps > 0 && kbps != first.kbps {
			return out, nil
		}
	}
	out.LengthMS = int((size - start) * 8 / int64(first.kbps))
	return out, nil
}

// bitrateIn is the bitrate of the first of three frames in a row in b; 0 when
// there are none. Two could be chance in the middle of a file.
func bitrateIn(b []byte, rate int) int {
	for i := range b {
		at := i
		for row := 0; row < 3; row++ {
			f, ok := readMP3Frame(b[min(at, len(b)):])
			if !ok || f.rate != rate {
				break
			}
			if at += f.size; row == 2 {
				first, _ := readMP3Frame(b[i:])
				return first.kbps
			}
		}
	}
	return 0
}
