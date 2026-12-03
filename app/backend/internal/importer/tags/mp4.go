package tags

import (
	"encoding/binary"
	"io"
	"strings"
)

// maxBoxes is the most MP4 boxes looked at in one file.
const maxBoxes = 4096

// mp4 walks the boxes of an MP4 file (.m4a, .mp4). The movie box may sit
// after the audio data, so boxes are skipped by seeking, and large ones
// (audio, cover art) are never read.
type mp4 struct {
	r    io.ReadSeeker
	seen int
}

// walk visits the boxes in [pos, stop); fn returns true to stop.
func (m *mp4) walk(pos, stop int64, fn func(kind string, body, end int64) bool) {
	for pos+8 <= stop && m.seen < maxBoxes {
		m.seen++
		var h [16]byte
		if _, err := m.r.Seek(pos, io.SeekStart); err != nil {
			return
		}
		if _, err := io.ReadFull(m.r, h[:8]); err != nil {
			return
		}
		size, hdr := int64(binary.BigEndian.Uint32(h[:4])), int64(8)
		switch size {
		case 0: // to the end of its parent
			size = stop - pos
		case 1: // a 64-bit size follows
			if _, err := io.ReadFull(m.r, h[8:16]); err != nil {
				return
			}
			size, hdr = int64(binary.BigEndian.Uint64(h[8:16])), 16
		}
		if size < hdr || size > stop-pos {
			return
		}
		if fn(string(h[4:8]), pos+hdr, pos+size) {
			return
		}
		pos += size
	}
}

// raw reads [pos, end) when it is small.
func (m *mp4) raw(pos, end int64) ([]byte, bool) {
	n := end - pos
	if n < 0 || n > maxValueBytes*4 {
		return nil, false
	}
	if _, err := m.r.Seek(pos, io.SeekStart); err != nil {
		return nil, false
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(m.r, b); err != nil {
		return nil, false
	}
	return b, true
}

// movie calls fn for each box of the movie box, then stops.
func (m *mp4) movie(fn func(kind string, body, end int64)) {
	end, err := m.r.Seek(0, io.SeekEnd)
	if err != nil {
		return
	}
	m.walk(0, end, func(kind string, body, bend int64) bool {
		if kind != "moov" {
			return false
		}
		m.walk(body, bend, func(kind string, body, end int64) bool {
			fn(kind, body, end)
			return false
		})
		return true
	})
}

// readMP4 reads the tags of an MP4 file: the iTunes-style items under
// moov > udta > meta > ilst (or moov > meta > ilst), including the free-form
// MusicBrainz ids, and the QuickTime-style items named by a keys box.
func readMP4(r io.ReadSeeker) (Tags, error) {
	var t Tags
	m := &mp4{r: r}
	var meta func(body, end int64)
	meta = func(body, end int64) {
		// A meta box is a full box (4 bytes of version and flags), but
		// QuickTime files may leave them out: then a box header starts there.
		if b, ok := m.raw(body, body+8); ok && string(b[4:8]) != "hdlr" {
			body += 4
		}
		var keys []string
		m.walk(body, end, func(kind string, body, end int64) bool {
			switch kind {
			case "keys":
				keys = m.keys(body, end)
			case "ilst":
				m.ilst(&t, keys, body, end)
			}
			return false
		})
	}
	m.movie(func(kind string, body, end int64) {
		switch kind {
		case "meta":
			meta(body, end)
		case "udta":
			m.walk(body, end, func(kind string, body, end int64) bool {
				if kind == "meta" {
					meta(body, end)
				}
				return false
			})
		}
	})
	if t.Empty() {
		return t, ErrNoTags
	}
	return t, nil
}

// keys reads the names of a QuickTime keys box; item n of ilst is keys[n-1].
func (m *mp4) keys(body, end int64) []string {
	var out []string
	m.walk(body+8, end, func(_ string, kb, ke int64) bool { // version, flags and count
		if len(out) >= maxFrames {
			return true
		}
		name, _ := m.raw(kb, ke)
		out = append(out, string(name))
		return false
	})
	return out
}

// mp4Names maps item names to the keys set understands.
var mp4Names = map[string]string{
	"\xa9nam": "TITLE", "\xa9ART": "ARTIST", "\xa9alb": "ALBUM", "aART": "ALBUMARTIST",
	// QuickTime-style names (a keys box), as Apple and ffmpeg write them.
	"com.apple.quicktime.title": "TITLE", "com.apple.quicktime.artist": "ARTIST",
	"com.apple.quicktime.album": "ALBUM", "com.apple.quicktime.albumartist": "ALBUMARTIST",
	"title": "TITLE", "artist": "ARTIST", "album": "ALBUM", "album_artist": "ALBUMARTIST",
	"track": "TRACKNUMBER", "disc": "DISCNUMBER",
	// Picard and beets write the recording id as "MusicBrainz Track Id" in MP4.
	"musicbrainz track id": "MUSICBRAINZ_TRACKID",
}

// ilst reads the items of an ilst box.
func (m *mp4) ilst(t *Tags, keys []string, body, end int64) {
	m.walk(body, end, func(kind string, body, end int64) bool {
		name := kind
		if n := binary.BigEndian.Uint32([]byte(kind)); keys != nil && n >= 1 && int(n) <= len(keys) {
			name = keys[n-1]
		}
		var value []byte
		var typ byte
		m.walk(body, end, func(k string, b, e int64) bool {
			switch k {
			case "name": // a free-form item: ----, mean, name, data
				if v, ok := m.raw(b+4, e); ok {
					name = string(v)
				}
			case "data":
				if value == nil {
					if h, ok := m.raw(b, b+8); ok { // type and locale
						typ = h[3]
						value, _ = m.raw(b+8, e)
					}
				}
			}
			return false
		})
		if value == nil {
			return false
		}
		switch name {
		case "trkn", "disk": // binary: reserved, number, total
			if len(value) >= 4 && typ == 0 {
				n := int(binary.BigEndian.Uint16(value[2:4]))
				if name == "trkn" && t.Track == 0 && n <= 999 {
					t.Track = n
				} else if name == "disk" && t.Disc == 0 && n <= 999 {
					t.Disc = n
				}
			}
			return false
		}
		key, ok := mp4Names[name]
		if !ok {
			key, ok = mp4Names[strings.ToLower(name)]
		}
		if !ok {
			key = strings.ToUpper(name) // MusicBrainz free-form names set knows
		}
		if typ == 1 || typ == 0 { // UTF-8 text, or untyped
			t.set(key, string(value))
		}
		return false
	})
}

// mp4Length is the play length in milliseconds from the movie header
// (mvhd); 0 when it cannot be told.
func mp4Length(r io.ReadSeeker) int {
	m := &mp4{r: r}
	ms := 0
	m.movie(func(kind string, body, end int64) {
		if kind != "mvhd" || ms != 0 {
			return
		}
		b, ok := m.raw(body, min(end, body+32))
		if !ok || len(b) < 20 {
			return
		}
		var scale, dur uint64
		if b[0] == 1 && len(b) >= 32 {
			scale, dur = uint64(binary.BigEndian.Uint32(b[20:24])), binary.BigEndian.Uint64(b[24:32])
		} else {
			scale, dur = uint64(binary.BigEndian.Uint32(b[12:16])), uint64(binary.BigEndian.Uint32(b[16:20]))
		}
		if scale == 0 || dur == 0 || dur == 1<<64-1 || dur == 1<<32-1 && b[0] == 0 {
			return
		}
		if l := dur * 1000 / scale; l < 24*3600*1000 {
			ms = int(l)
		}
	})
	return ms
}
