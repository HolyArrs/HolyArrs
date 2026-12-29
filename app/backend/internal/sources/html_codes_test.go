package sources

import (
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// HTML codes in a feed's names, written any way a site writes them, match the
// title and never hide the other releases of the answer (#3312).
func TestHTMLCodesInFeedNames(t *testing.T) {
	lib := []mediafiles.TitleRef{
		{ID: 1, Kind: "movie", Name: "Tom at the Farm", Aliases: []string{"Tom à la ferme"}, Year: 2013},
		{ID: 2, Kind: "show", Name: "Angèle", Year: 2019},
		{ID: 3, Kind: "artist", Name: "Angèle"},
	}
	for _, c := range []struct {
		title string
		h     releasename.Hints
		want  int64
	}{
		{"Tom &agrave; la ferme 2013 1080p WEB-DL H264-GRP", releasename.Hints{}, 1},
		{"Tom &amp;agrave; la ferme 2013 1080p WEB-DL H264-GRP", releasename.Hints{}, 1},
		{"Tom &amp;#224; la ferme 2013 1080p WEB-DL H264-GRP", releasename.Hints{}, 1},
		{"<![CDATA[Tom &agrave; la ferme 2013 1080p WEB-DL H264-GRP]]>", releasename.Hints{}, 1},
		{"Ang&egrave;le S01E02 1080p WEB H264-GRP", releasename.Hints{Show: true}, 2},
		{"Ang&egrave;le - Brol (2018) [FLAC]", releasename.Hints{Music: true}, 3},
	} {
		items, err := parseItems([]byte(strings.Replace(tvRSS("CODED", "Dune.Part.Two.2024.1080p.WEB.H264-GRP"), "CODED", c.title, 1)), "torrent")
		if err != nil || len(items) != 2 {
			t.Errorf("%s: %d releases, %v", c.title, len(items), err)
			continue
		}
		if m := mediafiles.MatchRelease(parseItem(items[0], c.h, lib...), lib); m.Title == nil || m.Title.ID != c.want {
			t.Errorf("%s: read as %q, %+v", c.title, items[0].Title, m)
		}
	}
	// A code nobody knows is still a broken answer, not a guess.
	if _, err := parseItems([]byte(tvRSS("Tom &nosuchcode; 2013")), "torrent"); err == nil {
		t.Error("an unknown code was accepted")
	}
}
