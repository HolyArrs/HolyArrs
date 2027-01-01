package tags

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
)

func item(t *testing.T, b Book, name string) string {
	t.Helper()
	i := slices.IndexFunc(b.Items, func(i Item) bool { return i.Name == name })
	if i < 0 {
		return ""
	}
	return b.Items[i].Value
}

// A cover before the text of the tag is bigger than what a music read takes.
func TestReadBookPastABigCover(t *testing.T) {
	frame := func(id string, flags uint16, data []byte) []byte {
		out := append([]byte(id), ss(len(data))...)
		return append(binary.BigEndian.AppendUint16(out, flags), data...)
	}
	picture := append([]byte("\x00image/png\x00\x04\x00"), bytes.Repeat([]byte{7}, 2*MaxTagBytes)...)
	front := []byte("\x00image/png\x00\x03\x00front")
	body := bytes.Join([][]byte{
		frame("APIC", 0, picture),
		frame("APIC", 0, front),
		frame("TCOM", 0, []byte("\x03Imogen Vale")),
		frame("TALB", 0x0003, []byte{0, 0, 0, 5, 3, 0xFF, 0x00, 'a', 'b'}), // a data length, and unsynchronised
		frame("TXXX", 0, []byte("\x03SERIES\x00The Tidewater Lamps")),
		frame("MVIN", 0, []byte("\x032/3")),
	}, nil)
	raw := append(append([]byte("ID3\x04\x00\x00"), ss(len(body))...), body...)
	b, err := ReadBook(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"TCOM": "Imogen Vale", "TXXX:SERIES": "The Tidewater Lamps", "MVIN": "2/3", "TALB": "ab"} {
		if got := item(t, b, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if b.Picture == nil || string(b.Picture.Data) != "front" {
		t.Error("the front cover is not the one kept")
	}
	if _, err := Read(bytes.NewReader(raw)); !errors.Is(err, ErrNoTags) {
		t.Errorf("a music read stays within its limit: %v", err)
	}
}

func TestReadMP3(t *testing.T) {
	frame := func(rate byte, size int) []byte {
		f := make([]byte, size)
		copy(f, []byte{0xFF, 0xFB, rate << 4, 0xC0}) // MPEG 1, 44.1 kHz, one channel
		return f
	}
	steady := bytes.Repeat(frame(9, 417), 1000) // 128 kbit/s
	changing := append(bytes.Clone(steady), bytes.Repeat(frame(11, 626), 1000)...)
	counted := frame(9, 417)
	copy(counted[21:], "Xing\x00\x00\x00\x03")
	binary.BigEndian.PutUint32(counted[29:], 1000)
	binary.BigEndian.PutUint32(counted[33:], uint32(len(steady)))
	whole := append(counted, steady...)
	for name, c := range map[string]struct {
		data []byte
		ms   int
		err  error
	}{
		"steady":   {steady, 26062, nil},
		"changing": {changing, 0, nil},
		"counted":  {whole, 26122, nil},
		"cut":      {whole[:len(whole)/2], 26122, ErrCutShort},
		"none":     {make([]byte, 5000), 0, ErrNoAudio},
	} {
		got, err := ReadMP3(bytes.NewReader(c.data), int64(len(c.data)))
		if got.LengthMS != c.ms || !errors.Is(err, c.err) || err != nil && c.err == nil {
			t.Errorf("%s: %+v %v, want %d %v", name, got, err, c.ms, c.err)
		}
	}
}
