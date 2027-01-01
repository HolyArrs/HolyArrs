package mediafiles

import (
	"bytes"
	"testing"
)

// Frame headers at 48 kHz: AC-3 5.1 at 448 kbps, and E-AC-3 5.1 with six blocks.
var (
	ac3Head  = []byte{0x0b, 0x77, 0, 0, 0x1e, 0x40, 0xe1, 0}
	eac3Head = []byte{0x0b, 0x77, 0x03, 0xff, 0x3f, 0x80, 0, 0}
)

func mkvBlock(id uint32, track, flags byte, frame []byte, size int) []byte {
	return mkvEl(id, []byte{0x80 | track, 0, 0, flags}, frame, make([]byte, size-len(frame)))
}

func mkvStats(uid uint64, name, bps, app string) []byte {
	simple := func(n, v string) []byte {
		return mkvEl(ebmlSimpleTag, mkvStr(ebmlTagName, n), mkvStr(ebmlTagString, v))
	}
	return mkvEl(ebmlTagsID, mkvEl(ebmlTagID, mkvEl(ebmlTagTargets, mkvUint(ebmlTagTrackUID, uid)), simple(name, bps), simple("_STATISTICS_WRITING_APP", app)))
}

func audioBitrates(i Info) []int64 {
	var out []int64
	for _, t := range i.Tracks {
		if t.Kind == "audio" {
			out = append(out, t.Bitrate)
		}
	}
	return out
}

func wantBitrates(t *testing.T, name string, data []byte, want ...int64) {
	t.Helper()
	got := audioBitrates(inspectBytes(t, data))
	if len(got) != len(want) {
		t.Errorf("%s: bitrates %v, want %v", name, got, want)
		return
	}
	for n := range want {
		if got[n] != want[n] {
			t.Errorf("%s: bitrates %v, want %v", name, got, want)
		}
	}
}

func TestMatroskaAudioBitrateFromFrames(t *testing.T) {
	tracks := mkvEl(ebmlTracksID, mkvEntry(2, 1, "A_AC3"), mkvEntry(2, 2, "A_EAC3"), mkvEntry(2, 3, "A_AAC"))
	ac3 := mkvBlock(ebmlSimpleBlock, 1, 0x80, ac3Head, 1792)
	eac3 := mkvEl(ebmlBlockGroup, mkvBlock(ebmlBlock, 2, 0, eac3Head, 2560))
	aac := mkvBlock(ebmlSimpleBlock, 3, 0x80, []byte{1, 2, 3}, 400)
	wantBitrates(t, "frames", mkvMovie(mkvInfo(1000000, 5400000), tracks, mkvEl(ebmlClusterID, aac, ac3, eac3)), 448_000, 640_000, 0)
	laced := mkvBlock(ebmlSimpleBlock, 1, 0x82, ac3Head, 1792)
	wantBitrates(t, "laced", mkvMovie(mkvInfo(1000000, 5400000), tracks, mkvEl(ebmlClusterID, laced)), 0, 0, 0)
	wantBitrates(t, "damaged cluster", mkvMovie(mkvInfo(1000000, 5400000), tracks, mkvEl(ebmlClusterID, []byte{0, 0, 0})), 0, 0, 0)
}

func TestMatroskaAudioBitrateFromStatistics(t *testing.T) {
	const app = "mkvmerge v80.0 ('Roundabout') 64-bit"
	movie := func(writer string, tags []byte) []byte {
		info := mkvEl(ebmlInfoID, mkvUint(ebmlTimecodeScale, 1000000), mkvFloat(ebmlDurationID, 5400000), mkvStr(ebmlWritingApp, writer))
		tracks := mkvEl(ebmlTracksID, mkvEntry(2, 1, "A_DTS", mkvUint(ebmlTrackUID, 77)))
		cluster := mkvEl(ebmlClusterID, mkvUint(0xe7, 0))
		// The entry's size does not depend on the position, padded to 4 bytes.
		seek := func(at int) []byte {
			return mkvEl(ebmlSeekHeadID, mkvEl(ebmlSeekID, mkvEl(ebmlSeekIDID, mkvID(ebmlTagsID)), mkvEl(ebmlSeekPosition, u32(uint32(at)))))
		}
		at := len(seek(0)) + len(info) + len(tracks) + len(cluster)
		return mkvMovie(seek(at), info, tracks, cluster, tags)
	}
	wantBitrates(t, "BPS", movie(app, mkvStats(77, "BPS", "3912000", app)), 3_912_000)
	wantBitrates(t, "BPS-eng", movie(app, mkvStats(77, "BPS-eng", "1509000", app)), 1_509_000)
	wantBitrates(t, "another track", movie(app, mkvStats(78, "BPS", "3912000", app)), 0)
	wantBitrates(t, "not a number", movie(app, mkvStats(77, "BPS", "fast", app)), 0)
	wantBitrates(t, "copied by another program", movie("Lavf61.7.100", mkvStats(77, "BPS", "3912000", app)), 0)
}

func TestMP4AudioBitrate(t *testing.T) {
	audio := func(entry []byte) []byte {
		return mp4File(trak(tkhd(1, true, 0, 0), 48000, "soun", "eng", "", entry))
	}
	// 5.1 at 640 kbps in both.
	wantBitrates(t, "dac3", audio(audioEntry("ac-3", 2, bx("dac3", []byte{0x10, 0x3e, 0x40}))), 640_000)
	wantBitrates(t, "dec3", audio(audioEntry("ec-3", 2, bx("dec3", []byte{0x14, 0x00, 0x20, 0x0f, 0x00}))), 640_000)
	wantBitrates(t, "btrt", audio(audioEntry("Opus", 2, bx("btrt", u32(0), u32(200_000), u32(160_000)))), 160_000)
	config := esds([]byte{0x11, 0x90}, false)
	wantBitrates(t, "esds with none", audio(audioEntry("mp4a", 2, bx("esds", config))), 0)
	at := bytes.Index(config, []byte{0x40, 0x15}) + 9
	copy(config[at:], u32(192_000))
	wantBitrates(t, "esds", audio(audioEntry("mp4a", 2, bx("esds", config))), 192_000)
}

func TestAVIAudioBitrate(t *testing.T) {
	strf := append(append(le16(0x55), le16(2)...), append(le32(48000), le32(16000)...)...)
	audio := riffList("strl", aviStrh("auds", 1, 48000, 0), riffChunk("strf", strf))
	wantBitrates(t, "mp3", aviFile(riffList("hdrl", aviMain(40000, 100), audio)), 128_000)
}

func TestMainAudioBitrateFollowsTheTrack(t *testing.T) {
	info := map[string]any{"audio_track_list": []any{
		map[string]any{"codec": "ac3", "channels": "5.1", "language": "it", "bitrate": float64(448_000)},
		map[string]any{"codec": "ac3", "channels": "5.1", "language": "en", "bitrate": float64(640_000)},
		map[string]any{"codec": "ac3", "channels": "5.1", "language": "fr"},
	}}
	for _, c := range []struct {
		original string
		want     any
	}{{"it", float64(448_000)}, {"en", float64(640_000)}, {"fr", nil}} {
		SetMainAudio(info, c.original)
		if info["audio_bitrate"] != c.want {
			t.Errorf("%s: %v, want %v", c.original, info["audio_bitrate"], c.want)
		}
	}
}
