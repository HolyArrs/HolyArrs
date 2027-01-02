package tags

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
)

// maxSync is how far past the tag a first MP3 frame is looked for.
const maxSync = 64 << 10

// LengthFile is the play length of an MP3, FLAC, MP4 (.m4a) or Ogg (.opus, .ogg) file in
// milliseconds, read from its headers only (a FLAC STREAMINFO block, an MP4
// movie header, the last Ogg page, an MP3 Xing or VBRI header, or a constant bitrate times the size); 0 when it cannot be told.
func LengthFile(path string) int {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	return Length(f, fi.Size())
}

// Length is LengthFile for an open file of size bytes.
func Length(r io.ReadSeeker, size int64) int {
	var h [10]byte
	if _, err := io.ReadFull(r, h[:4]); err != nil {
		return 0
	}
	start := int64(0)
	if string(h[:3]) == "ID3" {
		if _, err := io.ReadFull(r, h[4:10]); err != nil {
			return 0
		}
		n, ok := syncsafe(h[6:10])
		if !ok {
			return 0
		}
		start = int64(n) + 10
		if h[5]&0x10 != 0 {
			start += 10 // a footer
		}
		if _, err := r.Seek(start, io.SeekStart); err != nil {
			return 0
		}
		if _, err := io.ReadFull(r, h[:4]); err != nil {
			return 0
		}
	}
	if string(h[:4]) == "fLaC" {
		return flacLength(r)
	}
	if start == 0 {
		if string(h[:4]) == "OggS" {
			if _, err := r.Seek(0, io.SeekStart); err != nil {
				return 0
			}
			return oggLength(r, size)
		}
		if _, err := io.ReadFull(r, h[4:8]); err == nil && string(h[4:8]) == "ftyp" {
			return mp4Length(r)
		}
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0
	}
	buf := make([]byte, maxSync)
	n, _ := io.ReadFull(r, buf)
	return mp3Length(buf[:n], size-start)
}

// flacLength reads the STREAMINFO block, which comes first: 20 bits of
// sample rate and 36 bits of total samples.
func flacLength(r io.Reader) int {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil || h[0]&0x7F != 0 {
		return 0
	}
	var si [34]byte
	if _, err := io.ReadFull(r, si[:]); err != nil {
		return 0
	}
	rate := int64(si[10])<<12 | int64(si[11])<<4 | int64(si[12])>>4
	samples := int64(si[13]&0x0F)<<32 | int64(binary.BigEndian.Uint32(si[14:18]))
	if rate == 0 || samples == 0 {
		return 0
	}
	return int(samples * 1000 / rate)
}

var (
	mp3Rates = [3][3]int{{44100, 48000, 32000}, {22050, 24000, 16000}, {11025, 12000, 8000}} // MPEG 1, 2, 2.5
	// kbit/s by [MPEG 1 or 2][layer 1, 2, 3][index]
	mp3Bitrates = [2][3][16]int{
		{{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
			{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
			{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}},
		{{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
			{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
			{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}},
	}
)

// mp3Frame is what the header of an MP3 frame says.
type mp3Frame struct {
	kbps, rate, samples int // samples a channel in one frame
	size                int // in bytes
	side                int // where a Xing header starts
	channels            int
}

// readMP3Frame reads the frame header at the start of b.
func readMP3Frame(b []byte) (mp3Frame, bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return mp3Frame{}, false
	}
	ver, layer := (b[1]>>3)&3, (b[1]>>1)&3
	bri, sri := b[2]>>4, (b[2]>>2)&3
	if ver == 1 || layer == 0 || bri == 0 || bri == 15 || sri == 3 {
		return mp3Frame{}, false
	}
	mpeg := map[byte]int{3: 0, 2: 1, 0: 2}[ver] // MPEG 1, 2, 2.5
	l := 3 - int(layer)                         // 0 layer 1, 1 layer 2, 2 layer 3
	f := mp3Frame{rate: mp3Rates[mpeg][sri], kbps: mp3Bitrates[min(mpeg, 1)][l][bri],
		samples: map[int]int{0: 384, 1: 1152, 2: 1152}[l], side: 32 + 4, channels: 2}
	if l == 2 && mpeg > 0 {
		f.samples = 576
	}
	mono := b[3]>>6 == 3
	if mono {
		f.channels = 1
	}
	switch {
	case mpeg == 0 && mono, mpeg > 0 && !mono:
		f.side = 17 + 4
	case mpeg > 0 && mono:
		f.side = 9 + 4
	}
	pad := int(b[2]>>1) & 1
	f.size = f.samples/8*f.kbps*1000/f.rate + pad
	if l == 0 {
		f.size = (12*f.kbps*1000/f.rate + pad) * 4
	}
	return f, true
}

// frames is the number of frames that the Xing, Info or VBRI header in the
// first frame b counts, and the bytes they take; 0 when it does not say.
func (f mp3Frame) frames(b []byte) (n, size int64) {
	if x := f.side; len(b) >= x+12 && (bytes.Equal(b[x:x+4], []byte("Xing")) || bytes.Equal(b[x:x+4], []byte("Info"))) {
		flags := binary.BigEndian.Uint32(b[x+4 : x+8])
		if flags&1 != 0 {
			n = int64(binary.BigEndian.Uint32(b[x+8 : x+12]))
			if flags&2 != 0 && len(b) >= x+16 {
				size = int64(binary.BigEndian.Uint32(b[x+12 : x+16]))
			}
		}
	}
	if n == 0 && len(b) >= 36+18 && bytes.Equal(b[36:40], []byte("VBRI")) {
		n, size = int64(binary.BigEndian.Uint32(b[50:54])), int64(binary.BigEndian.Uint32(b[46:50]))
	}
	return n, size
}

// length is how long n frames play, in milliseconds.
func (f mp3Frame) length(n int64) int { return int(n * int64(f.samples) * 1000 / int64(f.rate)) }

// firstFrame finds the first frame in b that counts the file's frames or is
// followed by another one.
func firstFrame(b []byte) (at int, f mp3Frame, frames, size int64, ok bool) {
	for i := 0; i+4 <= len(b); i++ {
		if f, ok = readMP3Frame(b[i:]); !ok {
			continue
		}
		if frames, size = f.frames(b[i:]); frames > 0 {
			return i, f, frames, size, true
		}
		if next := i + f.size; next+1 < len(b) && b[next] == 0xFF && b[next+1]&0xE0 == 0xE0 {
			return i, f, 0, 0, true
		}
	}
	return 0, mp3Frame{}, 0, 0, false
}

// mp3Length finds the first frame in b (the bytes after the tag) and reads
// its Xing, Info or VBRI frame count, else takes the bitrate as constant
// over audio bytes.
func mp3Length(b []byte, audio int64) int {
	at, f, frames, _, ok := firstFrame(b)
	switch {
	case !ok:
		return 0
	case frames > 0:
		return f.length(frames)
	}
	return int(max(audio-int64(at), 0) * 8 / int64(f.kbps))
}
