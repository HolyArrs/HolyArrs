package importer

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A file the reader could not follow to the end says nothing of its
// subtitles: an empty list would read as "known to have none", which a
// negated or "no subtitles" test then fits.
func TestFactsOmitSubtitlesUnlessReadToTheEnd(t *testing.T) {
	tracks := []mediafiles.SubtitleTrack{{Language: "en"}, {Language: "fr"}, {Language: "en"}}
	for _, status := range []string{"unsupported", "partial", "error", ""} {
		facts := factsOf(mediafiles.Info{Status: status, SubtitleTracks: tracks})
		if _, ok := facts["subtitle_languages"]; ok {
			t.Errorf("status %q stores subtitle languages", status)
		}
		if got := mediafiles.FileSubtitles(facts); got != nil {
			t.Errorf("status %q reads as %#v, want unknown", status, got)
		}
	}
	facts := factsOf(mediafiles.Info{Status: "complete", SubtitleTracks: tracks})
	if got := mediafiles.FileSubtitles(facts); !slices.Equal(got, []string{"en", "fr"}) {
		t.Errorf("complete read: %#v", got)
	}
	facts = factsOf(mediafiles.Info{Status: "complete"})
	if got := mediafiles.FileSubtitles(facts); got == nil || len(got) != 0 {
		t.Errorf("complete read with no tracks: %#v, want known none", got)
	}
}
