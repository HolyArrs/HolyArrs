package tags

import (
	"encoding/binary"
	"io"
	"math"
)

// maxChunks is how many chunks of a WAV or AIFF file are looked at.
const maxChunks = 256

// chunkLength is the play length of the WAV or AIFF file that starts at start;
// 0 for any other file, and for sound that is packed. mp3 tells whether the file
// may hold MP3 frames: a WAV file that says so, and any other file.
func chunkLength(r io.ReadSeeker, start, size int64) (ms int, mp3 bool) {
	var h [12]byte
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0, true
	}
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, true
	}
	switch id, kind := string(h[:4]), string(h[8:]); {
	case id == "FORM" && (kind == "AIFF" || kind == "AIFC"):
		return aiffLength(r, start+12, size, kind == "AIFC"), false
	case (id == "RIFF" || id == "RF64") && kind == "WAVE":
		return wavLength(r, start+12, size)
	}
	return 0, true
}

// eachChunk calls f with the name and size of every chunk from at on, with r
// at the chunk's data, until f says stop or the file ends.
func eachChunk(r io.ReadSeeker, at, size int64, order binary.ByteOrder, f func(name string, at, n int64) (stop bool)) {
	for i := 0; i < maxChunks && at+8 <= size; i++ {
		var h [8]byte
		if _, err := r.Seek(at, io.SeekStart); err != nil {
			return
		}
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return
		}
		n := int64(order.Uint32(h[4:]))
		if f(string(h[:4]), at+8, n) {
			return
		}
		at += 8 + n + n&1 // chunks start on even bytes
	}
}

// aiffLength reads the COMM chunk: the number of sample frames and the sample
// rate. A packed AIFC codec counts packets there, so its length is not told.
func aiffLength(r io.ReadSeeker, at, size int64, packed bool) int {
	ms := 0
	eachChunk(r, at, size, binary.BigEndian, func(name string, _, n int64) bool {
		if name != "COMM" {
			return false
		}
		var c [22]byte
		want := 18
		if packed {
			want = 22
		}
		if n < int64(want) {
			return true
		}
		if _, err := io.ReadFull(r, c[:want]); err != nil {
			return true
		}
		width := (int64(binary.BigEndian.Uint16(c[6:8])) + 7) / 8 // bytes a sample
		if packed {
			// Some codecs tell the bits of the sound before packing.
			switch string(c[18:22]) {
			case "NONE", "twos", "sowt":
			case "raw ", "alaw", "ALAW", "ulaw", "ULAW":
				width = 1
			case "in24":
				width = 3
			case "in32", "fl32", "FL32":
				width = 4
			case "fl64", "FL64":
				width = 8
			default:
				return true
			}
		}
		// A program that wrote to a pipe puts a stand-in here, more frames than
		// the file can hold.
		frame := int64(binary.BigEndian.Uint16(c[:2])) * width
		if frames := int64(binary.BigEndian.Uint32(c[2:6])); frame > 0 && frames <= (size-at)/frame {
			ms = playMS(frames, extended(c[8:18]))
		}
		return true
	})
	return ms
}

// extended reads the whole part of an 80-bit float, as AIFF writes its sample
// rate; 0 for one that is negative or no sample rate.
func extended(b []byte) int64 {
	exp := int(binary.BigEndian.Uint16(b)) - 16383
	if exp < 0 || exp > 31 {
		return 0
	}
	return int64(binary.BigEndian.Uint64(b[2:]) >> (63 - exp))
}

// longerForm is what follows the codec in the sub-format GUID of a fmt chunk in
// its longer form, WAVE_FORMAT_EXTENSIBLE.
const longerForm = "\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"

// wavLength divides the size of the data chunk by the bytes a second the fmt
// chunk tells. For a packed codec that number is often made up, so its length
// is not told; mp3 is set when that codec is MPEG audio.
func wavLength(r io.ReadSeeker, at, size int64) (ms int, mp3 bool) {
	perSecond, long := int64(0), int64(0)
	eachChunk(r, at, size, binary.LittleEndian, func(name string, at, n int64) bool {
		switch name {
		case "ds64": // the size of data over 4 GB
			var c [16]byte
			if n < 16 {
				return true
			}
			if _, err := io.ReadFull(r, c[:]); err != nil {
				return true
			}
			long = int64(binary.LittleEndian.Uint64(c[8:]))
		case "fmt ":
			var c [40]byte
			if n < 16 {
				return true
			}
			if _, err := io.ReadFull(r, c[:min(n, 40)]); err != nil {
				return true
			}
			codec := binary.LittleEndian.Uint16(c[:2])
			if codec == 0xFFFE && string(c[26:]) == longerForm {
				codec = binary.LittleEndian.Uint16(c[24:26])
			}
			switch codec {
			case 1, 3, 6, 7: // whole numbers, floats, A-law, mu-law
			case 0x50, 0x55: // MPEG audio, MP3
				mp3 = true
				return true
			default:
				return true
			}
			perSecond = int64(binary.LittleEndian.Uint32(c[8:12]))
			if rate, frame := binary.LittleEndian.Uint32(c[4:8]), binary.LittleEndian.Uint16(c[12:14]); int64(rate)*int64(frame) != perSecond {
				return true
			}
		case "data":
			// A program that wrote to a pipe, and one that wrote over 4 GB, put
			// a stand-in here: ds64 tells the size, or the data runs to the end
			// of the file.
			if standIn := n >= math.MaxUint32-1; standIn && long > 0 {
				n = long
			} else if standIn || n == 0 {
				n = size
			}
			ms = playMS(min(n, size-at), perSecond)
			return true
		}
		return false
	})
	return ms, mp3
}

// maxPlayMS is 12 days: no sound plays longer, and twice as much, which the
// importer's check for a whole album in one file takes, still fits a 32-bit int.
const maxPlayMS = math.MaxInt32 / 2

// playMS is n things at so many a second in milliseconds; 0 when it cannot be.
func playMS(n, perSecond int64) int {
	if n <= 0 || n > math.MaxInt64/1000 || perSecond <= 0 {
		return 0
	}
	ms := n * 1000 / perSecond
	if ms > maxPlayMS {
		return 0
	}
	return int(ms)
}
