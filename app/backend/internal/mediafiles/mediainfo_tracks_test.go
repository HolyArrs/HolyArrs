package mediafiles

import (
	"bytes"
	"testing"
)

// A remux with many dubs and subtitles: each track entry carries the dozen
// or so elements mkvmerge writes.
func TestInspectReaderAtReadsManyTracks(t *testing.T) {
	entry := func(kind, number uint64, codec string) []byte {
		var extra [][]byte
		for _, id := range []uint32{0x73c5, 0x88, 0x55aa, 0x9c, 0x6de7, 0x55ab, 0x55ac, 0x55ae, 0x55af} {
			extra = append(extra, mkvUint(id, 0))
		}
		extra = append(extra, mkvStr(0x22b59c, "eng"), mkvStr(0x22b59d, "en"), mkvStr(0x536e, "Track"))
		return mkvEntry(kind, number, codec, extra...)
	}
	tracks := [][]byte{entry(1, 1, "V_MPEGH/ISO/HEVC")}
	for i := range 17 {
		tracks = append(tracks, entry(2, uint64(i+2), "A_EAC3"))
	}
	for i := range 140 {
		tracks = append(tracks, entry(0x11, uint64(i+19), "S_TEXT/UTF8"))
	}
	data := matroskaFixture("matroska", tracks...)

	got, err := InspectReaderAt(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tracks) != 158 || got.AudioTracks != 17 || len(got.SubtitleTracks) != 140 || got.VideoCodec != "hevc" {
		t.Fatalf("tracks %d, audio %d, subtitles %d, video %q", len(got.Tracks), got.AudioTracks, len(got.SubtitleTracks), got.VideoCodec)
	}
}
