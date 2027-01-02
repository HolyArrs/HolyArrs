package books

import (
	"encoding/binary"

	"golang.org/x/text/encoding/charmap"
)

// readMOBI reads the header record of a Kindle file (mobi, prc, azw, azw3) and
// its cover.
func readMOBI(b *budget, size int64) (File, []byte, error) {
	out := File{Type: MOBI}
	broken := func(detail string) (File, []byte, error) { return out, nil, refuse(Damaged, detail) }
	head, err := b.part(0, 78, 78)
	if err != nil {
		return broken("its header is cut short")
	}
	count := int64(binary.BigEndian.Uint16(head[76:]))
	list, err := b.part(78, count*8, 1<<20)
	if err != nil || count < 2 {
		return broken("its list of parts is cut short")
	}
	at := make([]int64, count+1)
	for i := range count {
		at[i] = int64(binary.BigEndian.Uint32(list[i*8:]))
		if at[i] >= size || i > 0 && at[i] < at[i-1] || at[i] < 78+count*8 {
			return broken("the file ends before its last part; the download may have stopped early")
		}
	}
	at[count] = size
	if end, err := b.part(at[count-1], min(size-at[count-1], 64), 64); err != nil || zeros(end) {
		return broken("its last part is empty; the download may have stopped early")
	}
	rec, err := b.part(at[0], at[1]-at[0], maxText)
	if err != nil {
		return out, nil, err
	}
	if len(rec) < 132 || string(rec[16:20]) != "MOBI" {
		return broken("its book header is missing")
	}
	u32 := func(off int) uint32 {
		if off+4 > len(rec) {
			return 0
		}
		return binary.BigEndian.Uint32(rec[off:])
	}
	if u32(36) >= 8 {
		out.Type = AZW3
	}
	decode := func(v []byte) string {
		if u32(28) == 1252 {
			v, _ = charmap.Windows1252.NewDecoder().Bytes(v)
		}
		return clean(string(v))
	}
	cover := out.Hints.exth(rec, u32(20), u32(128)&0x40 != 0, decode)
	if len(out.Hints.Titles) == 0 {
		if off, n := int64(u32(84)), int64(u32(88)); n < 1024 && off+n <= int64(len(rec)) {
			out.Hints.title(decode(rec[off:off+n]), FromTag, "full name")
		}
	}
	if binary.BigEndian.Uint16(rec[12:]) != 0 {
		return out, nil, refuse(Locked, "copy protected (Kindle)")
	}
	var picture []byte
	if first := int64(u32(108)); cover >= 0 && first+cover > 0 && first+cover < count {
		i := first + cover
		if picture, err = b.part(at[i], at[i+1]-at[i], maxPicture); err != nil {
			return out, nil, err
		}
	}
	return out, picture, nil
}

// exth reads the tag records after a MOBI header of length bytes, and gives
// the cover's place among the pictures, -1 when there is none.
func (h *Hints) exth(rec []byte, length uint32, has bool, decode func([]byte) string) (cover int64) {
	cover = -1
	if !has || uint64(length)+16+12 > uint64(len(rec)) {
		return cover
	}
	b := rec[16+length:]
	if string(b[:4]) != "EXTH" {
		return cover
	}
	n := binary.BigEndian.Uint32(b[8:])
	b = b[12:]
	var name string
	for ; n > 0 && len(b) >= 8; n-- {
		kind, size := binary.BigEndian.Uint32(b), binary.BigEndian.Uint32(b[4:])
		if size < 8 || uint64(size) > uint64(len(b)) {
			break
		}
		v := b[8:size]
		b = b[size:]
		switch kind {
		case 100:
			h.Authors = addPeople(h.Authors, decode(v), FromTag, "EXTH 100")
		case 101:
			h.Publishers = addHint(h.Publishers, decode(v), FromTag, "EXTH 101")
		case 104:
			h.isbn(decode(v), "EXTH 104")
		case 113, 504:
			h.asin(decode(v), map[uint32]string{113: "EXTH 113", 504: "EXTH 504"}[kind])
		case 503:
			name = decode(v)
		case 524:
			h.language(decode(v), "EXTH 524")
		case 201:
			if len(v) == 4 && binary.BigEndian.Uint32(v) < 1<<16 {
				cover = int64(binary.BigEndian.Uint32(v))
			}
		}
	}
	h.title(name, FromTag, "EXTH 503")
	return cover
}
