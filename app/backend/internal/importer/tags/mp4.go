package tags

import (
	"encoding/binary"
	"io"
	"strings"
)

// maxBoxes is the most MP4 boxes looked at in one file.
const maxBoxes = 4096

// readMP4 reads the iTunes-style tags of an .m4a or .mp4 file: the items
// under moov, udta, meta, ilst. r is at the start of the file. The movie box
// may sit after the audio data, so top-level boxes are skipped by seeking;
// large items (cover art) are never read.
func readMP4(r io.ReadSeeker) (Tags, error) {
	var t Tags
	seen := 0
	end, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return t, ErrNoTags
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return t, ErrNoTags
	}
	// walk visits the boxes in [pos, stop); fn returns true to stop.
	var walk func(pos, stop int64, fn func(kind string, body, bodyEnd int64) bool)
	walk = func(pos, stop int64, fn func(kind string, body, bodyEnd int64) bool) {
		for pos+8 <= stop && seen < maxBoxes {
			seen++
			var h [16]byte
			if _, err := r.Seek(pos, io.SeekStart); err != nil {
				return
			}
			if _, err := io.ReadFull(r, h[:8]); err != nil {
				return
			}
			size, hdr := int64(binary.BigEndian.Uint32(h[:4])), int64(8)
			switch size {
			case 0:
				size = stop - pos
			case 1:
				if _, err := io.ReadFull(r, h[8:16]); err != nil {
					return
				}
				size, hdr = int64(binary.BigEndian.Uint64(h[8:16])), 16
			}
			if size < hdr || pos+size > stop {
				return
			}
			if fn(string(h[4:8]), pos+hdr, pos+size) {
				return
			}
			pos += size
		}
	}
	// Items sit in moov > udta > meta > ilst, or moov > meta > ilst.
	var descend func(pos, stop int64)
	descend = func(pos, stop int64) {
		walk(pos, stop, func(kind string, body, bodyEnd int64) bool {
			switch kind {
			case "moov", "udta":
				descend(body, bodyEnd)
			case "meta":
				descend(body+4, bodyEnd) // version and flags
			case "ilst":
				readIlst(r, &t, walk, body, bodyEnd)
			}
			return false
		})
	}
	descend(0, end)
	if t.Empty() {
		return t, ErrNoTags
	}
	return t, nil
}

type walkFunc = func(pos, stop int64, fn func(kind string, body, bodyEnd int64) bool)

// readIlst reads the wanted items of an ilst box.
func readIlst(r io.ReadSeeker, t *Tags, walk walkFunc, body, bodyEnd int64) {
	walk(body, bodyEnd, func(kind string, body, bodyEnd int64) bool {
		switch kind {
		case "\xa9nam", "\xa9ART", "\xa9alb", "aART", "trkn", "disk":
			if v, ok := mp4Data(r, walk, body, bodyEnd); ok {
				mp4Set(t, kind, v)
			}
		case "----":
			var name string
			var val []byte
			walk(body, bodyEnd, func(k string, b, e int64) bool {
				switch k {
				case "name":
					if v, ok := mp4Raw(r, b+4, e); ok {
						name = string(v)
					}
				case "data":
					if v, ok := mp4Raw(r, b+8, e); ok {
						val = v
					}
				}
				return false
			})
			key := strings.ToUpper(name)
			if key == "MUSICBRAINZ TRACK ID" {
				key = "MUSICBRAINZ_TRACKID"
			}
			if val != nil {
				t.set(key, string(val))
			}
		}
		return false
	})
}

// mp4Raw reads the bytes of [pos, end) when they are small.
func mp4Raw(r io.ReadSeeker, pos, end int64) ([]byte, bool) {
	n := end - pos
	if n < 0 || n > maxValueBytes*4 {
		return nil, false
	}
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return nil, false
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, false
	}
	return b, true
}

// mp4Data is the payload of the first data box of an item.
func mp4Data(r io.ReadSeeker, walk walkFunc, body, bodyEnd int64) ([]byte, bool) {
	var out []byte
	var ok bool
	walk(body, bodyEnd, func(k string, b, e int64) bool {
		if k == "data" && !ok {
			out, ok = mp4Raw(r, b+8, e) // version, flags and locale
		}
		return ok
	})
	return out, ok
}

func mp4Set(t *Tags, kind string, v []byte) {
	switch kind {
	case "\xa9nam":
		t.set("TITLE", string(v))
	case "\xa9ART":
		t.set("ARTIST", string(v))
	case "\xa9alb":
		t.set("ALBUM", string(v))
	case "aART":
		t.set("ALBUMARTIST", string(v))
	case "trkn", "disk":
		if len(v) >= 4 {
			n := int(binary.BigEndian.Uint16(v[2:4]))
			if n >= 1 && n <= 999 {
				if kind == "trkn" && t.Track == 0 {
					t.Track = n
				} else if kind == "disk" && t.Disc == 0 {
					t.Disc = n
				}
			}
		}
	}
}
