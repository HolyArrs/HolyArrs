// Audio bitrates, in bits per second. A track whose container and first
// frame do not state one keeps 0: a guess would look like a fact.

package mediafiles

import (
	"encoding/binary"
	"slices"
	"strconv"
	"strings"
)

const (
	ebmlWritingApp   = 0x5741
	ebmlTrackUID     = 0x73c5
	ebmlTagsID       = 0x1254c367
	ebmlTagID        = 0x7373
	ebmlTagTargets   = 0x63c0
	ebmlTagTrackUID  = 0x63c5
	ebmlSimpleTag    = 0x67c8
	ebmlTagName      = 0x45a3
	ebmlTagString    = 0x4487
	ebmlSimpleBlock  = 0xa3
	ebmlBlockGroup   = 0xa0
	ebmlBlock        = 0xa1
	maxClusterBlocks = 256 // the elements of the first Cluster looked at
)

// ac3Kbps are the AC-3 bitrates by frame size code / 2, or by bit rate code.
var ac3Kbps = [19]int64{32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 448, 512, 576, 640}

func ac3Rate(code int) int64 {
	if code >= len(ac3Kbps) {
		return 0
	}
	return ac3Kbps[code] * 1000
}

// ac3FrameBitrate reads the bitrate from an AC-3 or E-AC-3 sync frame header.
// E-AC-3 does not state one, so it comes from size, the bytes of the frame with
// its dependent substreams; 0 when size is not known.
func ac3FrameBitrate(b []byte, size int64) int64 {
	if len(b) < 6 || b[0] != 0x0b || b[1] != 0x77 {
		return 0
	}
	rateCode := b[4] >> 6
	if rateCode == 3 {
		return 0
	}
	switch bsid := b[5] >> 3; {
	case bsid <= 8:
		return ac3Rate(int(b[4]&0x3f) >> 1)
	case bsid > 10 && bsid <= 16:
		samples := 256 * [4]int64{1, 2, 3, 6}[b[4]>>4&3]
		return size * 8 * [3]int64{48000, 44100, 32000}[rateCode] / samples
	}
	return 0
}

// mp4AudioBitrate reads the bitrate a box of an MP4 audio sample entry states.
func mp4AudioBitrate(kind string, b []byte) int64 {
	switch {
	case kind == "dac3" && len(b) >= 3:
		return ac3Rate(int(b[1]&3)<<3 | int(b[2]>>5))
	case kind == "dec3" && len(b) >= 2:
		return int64(binary.BigEndian.Uint16(b)>>3) * 1000
	case kind == "btrt" && len(b) >= 12:
		return int64(binary.BigEndian.Uint32(b[8:]))
	case kind == "esds":
		if config := esdsConfig(b); config != nil {
			return int64(binary.BigEndian.Uint32(config[9:]))
		}
	}
	return 0
}

// readAudioBitrates fills in the audio bitrates of a Matroska file: from the
// first AC-3 or E-AC-3 frame, else from the statistics mkvmerge writes. It is
// best effort: whatever cannot be read leaves the bitrate out.
func (p *matroskaParser) readAudioBitrates(start, end int64, tracks []Track) {
	missing := func() bool {
		return slices.ContainsFunc(tracks, func(t Track) bool { return t.Kind == "audio" && t.Bitrate == 0 })
	}
	if !missing() {
		return
	}
	app := ""
	var tags []int64
	for position := start; position < end; {
		element, next, err := p.readElement(position, end, true)
		if err != nil {
			break
		}
		if element.id == ebmlClusterID {
			p.readFirstFrames(element, tracks)
			break
		}
		switch element.id {
		case ebmlTagsID:
			tags = append(tags, position)
		case ebmlInfoID:
			_ = p.each(element.start, element.end, 2, func(child ebmlElement) error {
				var err error
				if child.id == ebmlWritingApp {
					app, err = p.readString(child)
				}
				return err
			})
		case ebmlSeekHeadID:
			_ = p.each(element.start, element.end, 2, func(seek ebmlElement) error {
				if seek.id != ebmlSeekID {
					return nil
				}
				id, at, err := p.readSeek(seek, start, end)
				if id == ebmlTagsID && at >= 0 {
					tags = append(tags, at)
				}
				return err
			})
		}
		position = next
	}
	for _, at := range tags {
		if app == "" || !missing() {
			return
		}
		if element, _, err := p.readElement(at, end, false); err == nil && element.id == ebmlTagsID {
			_ = p.each(element.start, element.end, 2, func(tag ebmlElement) error {
				if tag.id != ebmlTagID {
					return nil
				}
				return p.readStatistics(tag, app, tracks)
			})
		}
	}
}

// readFirstFrames reads the first AC-3 or E-AC-3 frame of each such track in a Cluster.
func (p *matroskaParser) readFirstFrames(cluster ebmlElement, tracks []Track) {
	waiting := map[uint64]*Track{}
	for i := range tracks {
		if t := &tracks[i]; t.Kind == "audio" && (t.Format == "ac3" || t.Format == "eac3") {
			waiting[uint64(t.Number)] = t
		}
	}
	read := func(block ebmlElement) error {
		number, n, _, err := p.readVINT(block.start, 8, false)
		if err != nil || waiting[number] == nil {
			return err
		}
		// After the track number: a 16-bit time and the flags, then the frame.
		frame := block.start + int64(n) + 3
		if frame+6 > block.end {
			return nil
		}
		b, err := readAt(p.r, frame-1, 7)
		if err != nil {
			return err
		}
		if b[0]&0x06 == 0 { // no lacing: the block is one frame
			waiting[number].Bitrate = ac3FrameBitrate(b[1:], block.end-frame)
		}
		delete(waiting, number)
		return nil
	}
	position := cluster.start
	for i := 0; i < maxClusterBlocks && len(waiting) > 0 && position < cluster.end; i++ {
		element, next, err := p.readElement(position, cluster.end, false)
		if err != nil {
			return
		}
		switch element.id {
		case ebmlSimpleBlock:
			err = read(element)
		case ebmlBlockGroup:
			err = p.each(element.start, element.end, 3, func(child ebmlElement) error {
				if child.id != ebmlBlock {
					return nil
				}
				return read(child)
			})
		}
		if err != nil {
			return
		}
		position = next
	}
}

// readStatistics reads one Tag for a track's BPS. Other programs copy these
// tags to files whose audio they changed, so they count only when the program
// that wrote them also wrote the file.
func (p *matroskaParser) readStatistics(tag ebmlElement, app string, tracks []Track) error {
	var uid uint64
	var bps int64
	by := ""
	err := p.each(tag.start, tag.end, 3, func(element ebmlElement) error {
		switch element.id {
		case ebmlTagTargets:
			return p.each(element.start, element.end, 4, func(child ebmlElement) error {
				var err error
				if child.id == ebmlTagTrackUID {
					uid, err = p.readUint(child)
				}
				return err
			})
		case ebmlSimpleTag:
			var name, value string
			err := p.each(element.start, element.end, 4, func(child ebmlElement) error {
				var err error
				switch child.id {
				case ebmlTagName:
					name, err = p.readString(child)
				case ebmlTagString:
					value, err = p.readString(child)
				}
				return err
			})
			// Older versions add a language: BPS-eng.
			switch {
			case name == "BPS" || strings.HasPrefix(name, "BPS-"):
				bps, _ = strconv.ParseInt(value, 10, 64)
			case strings.HasPrefix(name, "_STATISTICS_WRITING_APP"):
				by = value
			}
			return err
		}
		return nil
	})
	if err != nil || uid == 0 || bps <= 0 || by != app {
		return err
	}
	for i := range tracks {
		if t := &tracks[i]; t.Kind == "audio" && t.uid == uid && t.Bitrate == 0 {
			t.Bitrate = bps
		}
	}
	return nil
}
