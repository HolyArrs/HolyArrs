package bookfiles

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

func (b Book) album() string {
	if b.Album != "" {
		return b.Album
	}
	return b.Title
}

// mp3 is silence in frames of 72 milliseconds: MPEG 2.5, one channel, 8 kbit/s.
func mp3(b Book) []byte {
	frame := func(rate byte, size int) []byte {
		f := make([]byte, size)
		copy(f, []byte{0xFF, 0xE3, rate<<4 | 0x08, 0xC0})
		return f
	}
	n := b.seconds() * 1000 / 72
	var audio bytes.Buffer
	if !b.Uncounted && !b.Changing {
		first := frame(1, 72)
		copy(first[13:], "Info\x00\x00\x00\x03")
		binary.BigEndian.PutUint32(first[21:], uint32(n))
		binary.BigEndian.PutUint32(first[25:], uint32((n+1)*72))
		audio.Write(first)
	}
	for i := range n {
		if b.Changing && i > n/3 {
			audio.Write(frame(2, 144))
			continue
		}
		audio.Write(frame(1, 72))
	}
	return append(id3(b), audio.Bytes()...)
}

func id3(b Book) []byte {
	var body bytes.Buffer
	raw := func(id string, data []byte) {
		body.WriteString(id)
		_ = binary.Write(&body, binary.BigEndian, uint32(len(data)))
		body.Write([]byte{0, 0})
		body.Write(data)
	}
	put := func(id, v string) {
		if v != "" {
			raw(id, append([]byte{1, 0xFF, 0xFE}, utf16LE(v)...))
		}
	}
	named := func(name, v string) {
		if v != "" {
			raw("TXXX", append(append([]byte{0}, name...), append([]byte{0}, v...)...))
		}
	}
	number := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	put("TIT2", b.Title)
	put("TIT3", b.Subtitle)
	put("TALB", b.album())
	put("TPE1", strings.Join(b.Authors, "; "))
	put("TCOM", strings.Join(b.Narrators, "; "))
	put("TPUB", b.Publisher)
	put("TLAN", b.Language)
	put("TRCK", number(b.Track))
	put("TPOS", number(b.Disc))
	named("SERIES", b.Series)
	named("SERIES-PART", b.Place)
	named("ASIN", b.ASIN)
	named("ISBN", b.ISBN)
	if b.Cover {
		raw("APIC", append([]byte("\x00image/jpeg\x00\x03\x00"), cover(b.album())...))
	}
	for i, c := range b.Chapters {
		each := b.seconds() * 1000 / len(b.Chapters)
		data := append([]byte(fmt.Sprintf("ch%d", i)), 0)
		for _, v := range []uint32{uint32(i * each), uint32((i + 1) * each), 1<<32 - 1, 1<<32 - 1} {
			data = binary.BigEndian.AppendUint32(data, v)
		}
		title := append([]byte{0}, c...)
		data = append(data, "TIT2"...)
		data = binary.BigEndian.AppendUint32(data, uint32(len(title)))
		raw("CHAP", append(append(data, 0, 0), title...))
	}
	if body.Len() == 0 {
		return nil
	}
	n := body.Len()
	return append([]byte{'I', 'D', '3', 3, 0, 0, byte(n >> 21 & 0x7F), byte(n >> 14 & 0x7F), byte(n >> 7 & 0x7F), byte(n & 0x7F)}, body.Bytes()...)
}

func utf16LE(s string) []byte {
	var out []byte
	for _, r := range s { // no letter outside the first plane is used
		out = append(out, byte(r), byte(r>>8))
	}
	return out
}

func box(kind string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
	return append(append(out, kind...), body...)
}

func u32s(v ...uint32) []byte {
	var out []byte
	for _, x := range v {
		out = binary.BigEndian.AppendUint32(out, x)
	}
	return out
}

func u16s(v ...uint16) []byte {
	var out []byte
	for _, x := range v {
		out = binary.BigEndian.AppendUint16(out, x)
	}
	return out
}

// The setup of each AAC profile, for one channel at 8 kHz (24 kHz for xHE-AAC).
var aacSetups = map[string][]byte{
	"":         {0x15, 0x88},
	"HE-AAC":   {0x2D, 0x8C, 0x08, 0x00},
	"HE-AACv2": {0xED, 0x8C, 0x08, 0x00},
	"xHE-AAC":  {0xF9, 0x4C, 0x20},
}

const (
	aacRate  = 8000
	aacFrame = 1024
	aacSize  = 32 // bytes a frame
)

// aacSilence is one frame of a silent channel, filled up to aacSize bytes.
func aacSilence() []byte {
	out := make([]byte, aacSize)
	// 29 zero bits are the channel; then a fill element (110) of 26 bytes
	// (1111, 00001100), and the end (111).
	bits := func(at int, s string) {
		for i := range s {
			if s[i] == '1' {
				out[(at+i)/8] |= 0x80 >> ((at + i) % 8)
			}
		}
	}
	bits(29, "110"+"1111"+"00001100")
	bits(29+15+26*8, "111")
	return out
}

// m4b is an MP4 audiobook: the sound, then the index.
func m4b(b Book) []byte {
	frames := b.seconds() * aacRate / aacFrame
	ftyp := box("ftyp", []byte("M4B \x00\x00\x02\x00M4B M4A mp42isom"))
	var data bytes.Buffer
	for range frames {
		data.Write(aacSilence())
	}
	at := len(ftyp) + 8
	ms := uint32(b.seconds() * 1000)
	each := uint32(0)
	if n := len(b.Chapters); n > 0 {
		each = ms / uint32(n)
	}
	matrix := u32s(0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000)
	table := func(delta uint32, sizes []uint32, same uint32, count int, offset int) []byte {
		return bytes.Join([][]byte{box("stts", u32s(0, 1, uint32(count), delta)), box("stsc", u32s(0, 1, 1, uint32(count), 1)),
			box("stsz", u32s(0, same, uint32(count)), u32s(sizes...)), box("stco", u32s(0, 1, uint32(offset)))}, nil)
	}
	track := func(id, scale, length uint32, handler string, refs, head, entry, samples []byte) []byte {
		volume := uint16(0)
		if handler == "soun" {
			volume = 0x100
		}
		return box("trak",
			box("tkhd", u32s(7, 0, 0, id, 0, ms, 0, 0), u16s(0, 0, volume, 0), matrix, u32s(0, 0)), refs,
			box("mdia", box("mdhd", u32s(0, 0, 0, scale, length), u16s(0x55C4, 0)),
				box("hdlr", u32s(0, 0), []byte(handler), u32s(0, 0, 0), []byte{0}),
				box("minf", head, box("dinf", box("dref", u32s(0, 1), box("url ", u32s(1)))),
					box("stbl", box("stsd", u32s(0, 1), entry), samples))))
	}
	setup := aacSetups[b.Profile]
	descriptor := func(tag byte, body ...[]byte) []byte {
		joined := bytes.Join(body, nil)
		return append([]byte{tag, byte(len(joined))}, joined...)
	}
	esds := box("esds", u32s(0), descriptor(3, []byte{0, 1, 0},
		descriptor(4, []byte{0x40, 0x15, 0, 0, 0}, u32s(2000, 2000), descriptor(5, setup)), descriptor(6, []byte{2})))
	kind := "mp4a"
	if b.Locked {
		kind = "enca"
	}
	entry := box(kind, u32s(0), u16s(0, 1), u32s(0, 0), u16s(1, 16, 0, 0), u32s(aacRate<<16), esds)
	refs := []byte(nil)
	if b.TextTrack && each > 0 {
		refs = box("tref", box("chap", u32s(2)))
	}
	sound := track(1, aacRate, uint32(frames*aacFrame), "soun", refs, box("smhd", u32s(0, 0)), entry, table(aacFrame, nil, aacSize, frames, at))
	var words, list []byte
	switch {
	case each > 0 && b.TextTrack:
		var sizes []uint32
		start := at + data.Len()
		for _, c := range b.Chapters {
			sizes = append(sizes, uint32(2+len(c)))
			data.Write(u16s(uint16(len(c))))
			data.WriteString(c)
		}
		text := box("text", u32s(0), u16s(0, 1), u32s(0, 1), u16s(0, 0, 0), u32s(0, 0), u32s(0, 0), u16s(0, 0, 0), []byte{0, 0, 0})
		words = track(2, 1000, ms, "text", nil, box("gmhd", box("gmin", u32s(0), u16s(0x40, 0x8000, 0x8000, 0x8000, 0, 0))), text, table(each, sizes, 0, len(sizes), start))
	case each > 0:
		list = append(u32s(0x01000000, 0), byte(len(b.Chapters)))
		for i, c := range b.Chapters {
			list = binary.BigEndian.AppendUint64(list, uint64(i)*uint64(each)*10_000)
			list = append(append(list, byte(len(c))), c...)
		}
		list = box("chpl", list)
	}
	moov := box("moov", box("mvhd", u32s(0, 0, 0, 1000, ms, 0x10000), u16s(0x100, 0), u32s(0, 0), matrix, u32s(0, 0, 0, 0, 0, 0, 3)),
		sound, words, box("udta", list, box("meta", u32s(0), box("hdlr", u32s(0, 0), []byte("mdirappl"), u32s(0, 0), []byte{0}), box("ilst", items(b)))))
	return bytes.Join([][]byte{ftyp, box("mdat", data.Bytes()), moov}, nil)
}

func items(b Book) []byte {
	var out []byte
	data := func(kind uint32, v []byte) []byte { return box("data", u32s(kind, 0), v) }
	put := func(name, v string) {
		if v != "" {
			out = append(out, box(name, data(1, []byte(v)))...)
		}
	}
	named := func(name, v string) {
		if v != "" {
			out = append(out, box("----", box("mean", u32s(0), []byte("com.apple.iTunes")), box("name", u32s(0), []byte(name)), data(1, []byte(v)))...)
		}
	}
	number := func(name string, n int) {
		if n > 0 {
			out = append(out, box(name, data(0, u16s(0, uint16(n), 0, 0)))...)
		}
	}
	put("\xa9nam", b.Title)
	put("\xa9alb", b.album())
	put("\xa9ART", strings.Join(b.Authors, ", "))
	put("\xa9wrt", strings.Join(b.Narrators, ", "))
	put("\xa9pub", b.Publisher)
	number("trkn", b.Track)
	number("disk", b.Disc)
	named("SUBTITLE", b.Subtitle)
	named("SERIES", b.Series)
	named("SERIES-PART", b.Place)
	named("ASIN", b.ASIN)
	named("ISBN", b.ISBN)
	named("LANGUAGE", b.Language)
	if b.Cover {
		out = append(out, box("covr", data(13, cover(b.album())))...)
	}
	return out
}
