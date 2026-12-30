package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

func TestWithMusicFileFormatAndGoodEnough(t *testing.T) {
	rules := PickRulesBody{
		Steps:        []Step{{Quality: "lossy_high", Allowed: true}, {Quality: "lossless", Allowed: true}},
		GoodEnoughAt: "lossless",
	}
	v := Version{}
	ti := Title{Kind: "artist"}

	for _, tc := range []struct {
		name     string
		relPath  string
		relName  string
		info     map[string]any
		wantStep string
		wantGE   bool
	}{
		{name: "flac without tag", relPath: "Artist/Album/01 - Song.flac", relName: "01 - Song", wantStep: "lossless", wantGE: true},
		{name: "alac without tag", relPath: "Artist/Album/01 - Song.alac", relName: "01 - Song", wantStep: "lossless", wantGE: true},
		{name: "wav without tag", relPath: "Artist/Album/01 - Song.wav", relName: "01 - Song", wantStep: "lossless", wantGE: true},
		{name: "aiff without tag", relPath: "Artist/Album/01 - Song.aiff", relName: "01 - Song", wantStep: "lossless", wantGE: true},
		{name: "mp3 stays below lossless", relPath: "Artist/Album/01 - Song.mp3", relName: "01 - Song", wantStep: "", wantGE: false},
		{name: "m4a ambiguous without codec", relPath: "Artist/Album/01 - Song.m4a", relName: "01 - Song", wantStep: "", wantGE: false},
		{name: "m4a with flac codec", relPath: "Artist/Album/01 - Song.m4a", relName: "01 - Song", info: map[string]any{"audio_codec": "flac"}, wantStep: "lossless", wantGE: true},
		{name: "m4a with alac codec", relPath: "Artist/Album/01 - Song.m4a", relName: "01 - Song", info: map[string]any{"audio_codec": "alac"}, wantStep: "lossless", wantGE: true},
		{name: "explicit tag in release name kept", relPath: "Artist/Album/01 - Song.mp3", relName: "01 - Song [FLAC]", wantStep: "lossless", wantGE: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := File{RelativePath: tc.relPath, MediaInfo: tc.info}
			gotName := withMusicFileFormat(f, tc.relName, rules)
			gotStep := StepFor(releasename.Parse(JudgeName(gotName, f.MediaInfo), releasename.Hints{Music: true}))
			if tc.wantStep != "" && gotStep != tc.wantStep {
				t.Fatalf("step(%q) = %q, want %q", gotName, gotStep, tc.wantStep)
			}
			gotGE := OwnedFileReachesGoodEnough(f, tc.relName, v, ti, rules)
			if gotGE != tc.wantGE {
				t.Fatalf("OwnedFileReachesGoodEnough = %v, want %v (gotName=%q, step=%q)", gotGE, tc.wantGE, gotName, gotStep)
			}
		})
	}
}
