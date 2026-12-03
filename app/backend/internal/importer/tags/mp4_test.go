package tags

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func box(kind string, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	out := make([]byte, 8, 8+len(b))
	binary.BigEndian.PutUint32(out, uint32(8+len(b)))
	copy(out[4:], kind)
	return append(out, b...)
}

func dataBox(flags byte, payload []byte) []byte {
	return box("data", []byte{0, 0, 0, flags, 0, 0, 0, 0}, payload)
}

func textItem(kind, v string) []byte { return box(kind, dataBox(1, []byte(v))) }

func numItem(kind string, n, of int) []byte {
	p := []byte{0, 0, byte(n >> 8), byte(n), byte(of >> 8), byte(of), 0, 0}
	return box(kind, dataBox(0, p))
}

func freeform(name, v string) []byte {
	return box("----", box("mean", []byte{0, 0, 0, 0}, []byte("com.apple.iTunes")),
		box("name", []byte{0, 0, 0, 0}, []byte(name)), dataBox(1, []byte(v)))
}

// m4a builds an MP4 file: ftyp, the movie box (with the tag items) and audio
// data, in the order given by movieFirst.
func m4a(movieFirst bool, items ...[]byte) []byte {
	ilst := box("ilst", items...)
	meta := box("meta", []byte{0, 0, 0, 0}, box("hdlr", make([]byte, 24)), ilst, box("free", make([]byte, 40)))
	moov := box("moov", box("mvhd", make([]byte, 100)), box("udta", meta))
	mdat := box("mdat", make([]byte, 5000))
	ftyp := box("ftyp", []byte("M4A \x00\x00\x00\x00M4A mp42isom"))
	if movieFirst {
		return bytes.Join([][]byte{ftyp, moov, mdat}, nil)
	}
	return bytes.Join([][]byte{ftyp, mdat, moov}, nil)
}

func TestMP4(t *testing.T) {
	items := [][]byte{
		textItem("\xa9nam", "Young Black Male"),
		textItem("\xa9ART", "2Pac"),
		textItem("\xa9alb", "2Pacalypse Now"),
		textItem("aART", "2Pac"),
		numItem("trkn", 1, 13),
		numItem("disk", 2, 2),
		box("covr", dataBox(14, make([]byte, 300000))),
		freeform("MusicBrainz Album Id", "ce37f6b9-fa75-4e59-950f-716ec7e91637"),
		freeform("MusicBrainz Track Id", "cf3de2a9-4080-4f02-9008-62a646f0e22d"),
		freeform("MusicBrainz Release Group Id", "8a2ccd1c-1c6c-4f6e-8d8f-2a1a1b1c1d1e"),
	}
	for _, first := range []bool{true, false} {
		got, err := Read(bytes.NewReader(m4a(first, items...)))
		if err != nil {
			t.Fatalf("movieFirst=%v: %v", first, err)
		}
		want := Tags{Title: "Young Black Male", Artist: "2Pac", Album: "2Pacalypse Now", AlbumArtist: "2Pac", Track: 1, Disc: 2,
			ReleaseID: "ce37f6b9-fa75-4e59-950f-716ec7e91637", RecordingID: "cf3de2a9-4080-4f02-9008-62a646f0e22d",
			ReleaseGroupID: "8a2ccd1c-1c6c-4f6e-8d8f-2a1a1b1c1d1e"}
		if got != want {
			t.Errorf("movieFirst=%v:\n got %+v\nwant %+v", first, got, want)
		}
	}
}

func TestMP4NoTags(t *testing.T) {
	for name, b := range map[string][]byte{
		"no ilst":       bytes.Join([][]byte{box("ftyp", []byte("M4A \x00\x00\x00\x00")), box("moov", box("mvhd", make([]byte, 100)))}, nil),
		"empty ilst":    m4a(true),
		"only ftyp":     box("ftyp", []byte("M4A \x00\x00\x00\x00")),
		"bad track":     m4a(true, numItem("trkn", 0, 0)),
		"junk freeform": m4a(true, freeform("MusicBrainz Album Id", "not an id")),
	} {
		if got, err := Read(bytes.NewReader(b)); err == nil || !got.Empty() {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

func TestMP4Hostile(t *testing.T) {
	good := m4a(true, textItem("\xa9alb", "Album"))
	for n := 0; n < len(good); n += 7 { // every truncation is safe
		_, _ = Read(bytes.NewReader(good[:n]))
	}
	huge := append([]byte{}, good...)
	binary.BigEndian.PutUint32(huge[0:4], 0xFFFFFFF0) // ftyp claims more than the file
	if got, _ := Read(bytes.NewReader(huge)); !got.Empty() {
		t.Errorf("oversize box gave %+v", got)
	}
	// A box nested in itself many times stops at the box limit.
	loop := box("ftyp", []byte("M4A "))
	for i := 0; i < 20000; i++ {
		loop = append(loop, box("moov")...)
	}
	_, _ = Read(bytes.NewReader(loop))
}
