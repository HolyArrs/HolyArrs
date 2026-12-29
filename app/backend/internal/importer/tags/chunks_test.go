package tags

import (
	"bytes"
	"encoding/binary"
	"math/bits"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

func chunk(order binary.AppendByteOrder, name string, data []byte) []byte {
	b := append(order.AppendUint32([]byte(name), uint32(len(data))), data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

// aiff is a stereo 24-bit AIFF file, or an AIFC file of this codec; the
// chunks of before come ahead of the sound, and COMM after it when last.
func aiff(rate, frames uint32, codec string, sound []byte, last bool, before ...[]byte) []byte {
	be := binary.BigEndian
	exp := bits.Len32(rate) - 1
	comm := be.AppendUint32([]byte{0, 2}, frames)
	comm = append(comm, 0, 24)
	comm = be.AppendUint16(comm, uint16(16383+exp))
	comm = be.AppendUint64(comm, uint64(rate)<<(63-exp))
	kind := "AIFF"
	if codec != "" {
		kind, comm = "AIFC", append(append(comm, codec...), 0, 0)
	}
	parts := append(before, chunk(be, "COMM", comm), chunk(be, "SSND", append(make([]byte, 8), sound...)))
	if last {
		n := len(parts)
		parts[n-1], parts[n-2] = parts[n-2], parts[n-1]
	}
	return chunk(be, "FORM", append([]byte(kind), bytes.Join(parts, nil)...))
}

// wav is a stereo 24-bit WAV file.
func wav(rate uint32, sound []byte, before ...[]byte) []byte {
	le := binary.LittleEndian
	f := le.AppendUint32([]byte{1, 0, 2, 0}, rate)
	f = le.AppendUint32(f, rate*6)
	f = append(f, 6, 0, 24, 0)
	parts := append(before, chunk(le, "fmt ", f), chunk(le, "data", sound))
	return chunk(le, "RIFF", append([]byte("WAVE"), bytes.Join(parts, nil)...))
}

// quiet is seconds of soft stereo 24-bit noise at 44.1 kHz. The high byte of
// every small negative sample is 0xFF, which is how an MP3 frame starts.
func quiet(seconds int, order binary.ByteOrder) []byte {
	rng := rand.New(rand.NewPCG(1, 2))
	out := make([]byte, 0, seconds*44100*6)
	for range seconds * 44100 * 2 {
		v := uint32(rng.IntN(1<<17) - 1<<16)
		if order == binary.BigEndian {
			out = append(out, byte(v>>16), byte(v>>8), byte(v))
		} else {
			out = append(out, byte(v), byte(v>>8), byte(v>>16))
		}
	}
	return out
}

func lengthOf(t *testing.T, name string, b []byte) int {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return LengthFile(p)
}

// The sound of a WAV or AIFF file is never taken for MP3 frames.
func TestLengthFilePlainSound(t *testing.T) {
	be, le := quiet(10, binary.BigEndian), quiet(10, binary.LittleEndian)
	// Without this the files below would not show the mistake.
	if mp3Length(be[:maxSync], int64(len(be))) == 0 || mp3Length(le[:maxSync], int64(len(le))) == 0 {
		t.Fatal("the sound holds nothing that looks like an MP3 frame")
	}
	for _, c := range []struct {
		name string
		b    []byte
		want int
	}{
		{"song.aiff", aiff(44100, 441000, "", be, false), 10_000},
		{"song.aif", aiff(44100, 441000, "sowt", le, false), 10_000},
		{"song.wav", wav(44100, le), 10_000},
		{"cut.aiff", aiff(44100, 441000, "", be, false)[12:], 0},
		{"song.ape", append([]byte("MAC "), be...), 0},
		{"song.wv", append([]byte("wvpk"), be...), 0},
	} {
		if got := lengthOf(t, c.name, c.b); got != c.want {
			t.Errorf("%s: %d ms, want %d", c.name, got, c.want)
		}
	}
	// An .mp3 file is still searched, whatever case its name is in.
	cbr := cbrMP3(200)
	if got, want := lengthOf(t, "song.MP3", cbr), len(cbr)*8/128; got != want {
		t.Errorf("song.MP3: %d ms, want %d", got, want)
	}
}

func TestLengthChunks(t *testing.T) {
	sound := make([]byte, 44100*6) // a second
	odd := chunk(binary.BigEndian, "NAME", []byte("odd"))
	oddLE := chunk(binary.LittleEndian, "LIST", []byte("odd"))
	size := func(b []byte, name string, n uint32) []byte {
		b = bytes.Clone(b)
		binary.LittleEndian.PutUint32(b[bytes.Index(b, []byte(name))+4:], n)
		return b
	}
	rf64 := size(wav(44100, sound, chunk(binary.LittleEndian, "ds64", make([]byte, 28))), "data", 0xFFFFFFFF)
	copy(rf64, "RF64")
	noRate := wav(44100, sound)
	clear(noRate[28:32])
	minus := aiff(44100, 44100, "", sound, false)
	minus[bytes.Index(minus, []byte("COMM"))+16] |= 0x80
	tagged := func(tag uint16) []byte {
		b := wav(44100, sound)
		binary.LittleEndian.PutUint16(b[20:], tag)
		return b
	}
	avi := wav(44100, sound)
	copy(avi[8:], "AVI ")
	for _, codec := range []string{"NONE", "twos", "sowt", "in24", "in32", "fl32", "FL32", "fl64", "FL64", "alaw", "ALAW", "ulaw", "ULAW"} {
		b := aiff(44100, 44100, codec, sound, false)
		if got := chunkLength(bytes.NewReader(b), 0, int64(len(b))); got != 1000 {
			t.Errorf("aifc %s: %d ms, want 1000", codec, got)
		}
	}
	for tag, want := range map[uint16]int{1: 1000, 2: 0, 3: 1000, 6: 1000, 7: 1000, 0x11: 0, 0x55: 0, 0xFFFE: 1000} {
		b := tagged(tag)
		if got := chunkLength(bytes.NewReader(b), 0, int64(len(b))); got != want {
			t.Errorf("wav codec %#x: %d ms, want %d", tag, got, want)
		}
	}
	// Only the start of a file over 4 GB is needed.
	big := size(wav(44100, sound), "data", 0xFFFFFFFF)
	if got, want := chunkLength(bytes.NewReader(big), 0, 44+264600*20000), 20_000_000; got != want {
		t.Errorf("wav over 4 GB: %d ms, want %d", got, want)
	}
	// A stand-in can be fewer frames than a big file has bytes.
	piped := aiff(192000, 0x7F000000/6, "", sound, false)
	if got := chunkLength(bytes.NewReader(piped), 0, 192000*6*320); got != 0 {
		t.Errorf("big aiff from a pipe: %d ms, want 0", got)
	}
	for _, c := range []struct {
		name string
		b    []byte
		want int
	}{
		{"aiff", aiff(44100, 44100, "", sound, false), 1000},
		{"aiff 192 kHz", aiff(192000, 38400, "", sound, false), 200},
		{"aiff 8 kHz", aiff(8000, 4000, "", sound, false), 500},
		{"aiff from a pipe", aiff(44100, 0x7F000000/6, "", sound, false), 0},
		{"aiff odd chunk first", aiff(44100, 44100, "", sound, false, odd), 1000},
		{"aiff COMM last", aiff(44100, 44100, "", sound, true), 1000},
		{"aiff after id3", append(id3(3, [2]string{"TIT2", "x"}), aiff(44100, 44100, "", sound, false)...), 1000},
		{"aifc packed", aiff(44100, 44100, "ima4", sound, false), 0},
		{"aiff no frames", aiff(44100, 0, "", sound, false), 0},
		{"aiff negative rate", minus, 0},
		{"aiff cut in COMM", aiff(44100, 44100, "", nil, false)[:30], 0},
		{"wav", wav(44100, sound), 1000},
		{"wav after id3", append(id3(3, [2]string{"TIT2", "x"}), wav(44100, sound)...), 1000},
		{"wav odd chunk first", wav(44100, sound, oddLE), 1000},
		{"wav from a pipe", size(wav(44100, sound), "data", 0xFFFFFFFF), 1000},
		{"wav size not filled in", size(wav(44100, sound), "data", 0), 1000},
		{"wav cut short", wav(44100, sound)[:44+len(sound)/2], 500},
		{"rf64", rf64, 1000},
		{"wav no bytes a second", noRate, 0},
		{"wav no fmt", append([]byte("RIFF\x00\x00\x00\x00WAVE"), chunk(binary.LittleEndian, "data", sound)...), 0},
		{"riff of another kind", avi, 0},
		{"only a name", []byte("FORM"), 0},
	} {
		if got := length(bytes.NewReader(c.b), int64(len(c.b)), false); got != c.want {
			t.Errorf("%s: %d ms, want %d", c.name, got, c.want)
		}
	}
}

// An .mp3 file can carry its frames in a RIFF file; they are still found there.
func TestLengthMP3InRIFF(t *testing.T) {
	cbr := cbrMP3(200)
	inWAV := wav(44100, cbr)
	binary.LittleEndian.PutUint16(inWAV[20:], 0x55)
	for name, b := range map[string][]byte{
		"RMP3": append([]byte("RIFF\x00\x00\x00\x00RMP3data\x00\x00\x00\x00"), cbr...),
		"WAVE": inWAV,
	} {
		if got, want := lengthOf(t, "song.mp3", b), len(cbr)*8/128; got != want {
			t.Errorf("%s: %d ms, want %d", name, got, want)
		}
	}
}
