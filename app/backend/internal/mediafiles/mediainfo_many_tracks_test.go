package mediafiles

import (
	"bytes"
	"testing"
)

// manyTracks is a 4K HDR10 Matroska file with the given audio and subtitle
// tracks, each with the elements a real muxer writes.
func manyTracks(audio, subs int) []byte {
	tracks := [][]byte{mkvEntry(1, 1, "V_MPEGH/ISO/HEVC", mkvEl(ebmlVideoID,
		mkvUint(ebmlPixelWidth, 3840), mkvUint(ebmlPixelHeight, 2160),
		mkvEl(ebmlColourID, mkvUint(ebmlBitsPerChan, 10), mkvUint(ebmlTransferID, 16), mkvEl(ebmlMasteringID))))}
	entry := func(kind uint64, codec, lang, bcp string, parts ...[]byte) {
		common := append([][]byte{
			mkvUint(0x73c5, uint64(len(tracks)+1)), // TrackUID
			mkvUint(0x9c, 0),                       // FlagLacing
			mkvUint(ebmlFlagDefault, 0), mkvUint(ebmlFlagForced, 0), mkvUint(ebmlFlagHI, 0),
			mkvStr(ebmlLanguageID, lang), mkvStr(ebmlLanguageBCP47, bcp), mkvStr(ebmlNameID, "Track"),
			mkvEl(ebmlCodecPrivate, []byte{1}), mkvUint(ebmlDefaultDur, 1000000),
		}, parts...)
		tracks = append(tracks, mkvEntry(kind, uint64(len(tracks)+1), codec, common...))
	}
	for i := range audio {
		lang, bcp := "eng", "en"
		if i%2 == 1 {
			lang, bcp = "fre", "fr"
		}
		entry(2, "A_EAC3", lang, bcp, mkvEl(ebmlAudioID, mkvUint(ebmlChannelsID, 6)))
	}
	for i := range subs {
		lang, bcp := "ger", "de"
		if i == subs-1 {
			lang, bcp = "jpn", "ja"
		}
		entry(0x11, "S_HDMV/PGS", lang, bcp)
	}
	return matroskaFixture("matroska", tracks...)
}

func TestMatroska158Tracks(t *testing.T) {
	got := inspectBytes(t, manyTracks(17, 140))
	if got.Resolution() != 2160 || got.HDR != "HDR10" || got.BitDepth != 10 {
		t.Errorf("video: %d %s %d bit", got.Resolution(), got.HDR, got.BitDepth)
	}
	assertInfo(t, got, Info{Container: "matroska", VideoCodec: "hevc", Status: "complete", AudioLanguages: []string{"en", "fr"}, AudioTracks: 17})
	if len(got.Tracks) != 158 || len(got.AudioCodecs) != 17 || got.AudioCodecs[16] != "eac3" || got.AudioChannels[16] != 6 {
		t.Errorf("%d tracks, audio %v %v", len(got.Tracks), got.AudioCodecs, got.AudioChannels)
	}
	if n := len(got.SubtitleTracks); n != 140 || got.SubtitleTracks[0].Language != "de" || got.SubtitleTracks[n-1].Language != "ja" {
		t.Errorf("%d subtitles: %+v", n, got.SubtitleTracks)
	}
}

// Past a limit the first tracks are kept, and the audio counts as not fully known.
func TestMatroskaTooManyTracksKeepsTheFirst(t *testing.T) {
	video := mkvEntry(1, 1, "V_MPEGH/ISO/HEVC")
	audio := mkvEntry(2, 2, "A_EAC3", mkvStr(ebmlLanguageID, "eng"))
	for name, c := range map[string]struct {
		padding  int // empty elements in each subtitle track
		min, max int // tracks kept
	}{
		"track limit":   {0, maxTracks, maxTracks},
		"element limit": {40, 50, maxElements / 40},
	} {
		t.Run(name, func(t *testing.T) {
			tracks := [][]byte{video, audio}
			for i := range 20000 {
				tracks = append(tracks, mkvEntry(0x11, uint64(i+3), "S_TEXT/UTF8", bytes.Repeat(mkvEl(0xec), c.padding)))
			}
			data := matroskaFixture("matroska", tracks...)
			got, err := InspectReaderAt(limitedReaderAt{t, bytes.NewReader(data)}, int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			if n := len(got.Tracks); n < c.min || n > c.max {
				t.Errorf("%d tracks kept, want %d to %d", n, c.min, c.max)
			}
			if got.VideoCodec != "hevc" || got.AudioTracks != 1 || got.Status != "partial" || !got.AudioUnknown {
				t.Errorf("video %q, %d audio, status %s, audio unknown %v", got.VideoCodec, got.AudioTracks, got.Status, got.AudioUnknown)
			}
		})
	}
}
