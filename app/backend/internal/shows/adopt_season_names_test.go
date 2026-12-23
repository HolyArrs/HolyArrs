package shows

import (
	"fmt"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A file in a show's folder that names its season by the season's name is
// linked to that season's episode, not left for a person.
func TestMapEpisodeFilesReadsSeasonNames(t *testing.T) {
	for _, other := range [][]string{nil, {"Bleach Thousand-Year Blood War"}} {
		sh := metadata.Show{Source: "tvdb", Name: "Bleach", OtherNames: other,
			Seasons: []metadata.Season{{Number: 2, Name: "Season 2"}, {Number: 17, Name: "Thousand-Year Blood War"}},
			Episodes: []metadata.Episode{
				{Season: 2, Number: 22, Absolute: 42, Name: "Ulquiorra"}, {Season: 17, Number: 42, Absolute: 408, Name: "Son of Darkness"}}}
		for _, file := range []string{
			"[Knight-Subs] Bleach Thousand-Year Blood War - E42 - Son of Darkness (1080p CR WEB-DL).mkv",
			"[Knight-Subs] Bleach Thousand-Year Blood War - E42v2 - Son of Darkness (1080p CR WEB-DL).mkv",
			"[SubsPlease] Bleach - Thousand-Year Blood War - 42v2 (1080p) [ABCD1234].mkv",
		} {
			got := mapEpisodeFiles([]library.AdoptVideo{{Path: "Bleach/" + file, Size: 1}}, sh, mediafiles.OrderAired)[0]
			if !slices.Equal(got.Keys, [][2]int{{17, 42}}) {
				t.Errorf("other names %v, %q: %v %q", other, file, got.Keys, got.Why)
			}
		}
	}
}

// Files in a folder that count by running numbers after a season's name are
// still left for a person: the name alone does not say how they count.
func TestMapEpisodeFilesLeavesRunningNumbers(t *testing.T) {
	for _, source := range []string{"tvdb", "tmdb"} {
		sh := metadata.Show{Source: source, Name: "Some Show", Seasons: []metadata.Season{{Number: 2, Name: "Rising"}}}
		for n := 1; n <= 36; n++ {
			e := metadata.Episode{Season: 1, Number: n, Name: fmt.Sprintf("Name %d", n)}
			if n > 12 {
				e.Season, e.Number = 2, n-12
			}
			if source == "tvdb" {
				e.Absolute = n
			}
			sh.Episodes = append(sh.Episodes, e)
		}
		var vids []library.AdoptVideo
		for n := 13; n <= 36; n++ {
			vids = append(vids, library.AdoptVideo{Path: fmt.Sprintf("Some Show/[G] Some Show Rising - %d [1080p].mkv", n), Size: 1})
		}
		for _, f := range mapEpisodeFiles(vids, sh, mediafiles.OrderAired) {
			if len(f.Keys) > 0 {
				t.Errorf("%s: %s linked to %v", source, f.Path, f.Keys)
			}
		}
	}
}
