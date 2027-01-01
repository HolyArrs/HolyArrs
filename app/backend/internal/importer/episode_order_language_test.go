package importer

import (
	"path"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// An import by a chosen TMDB episode order names the file as a rename does.
func TestEpisodeOrderImportLanguage(t *testing.T) {
	namer, dater := mediafiles.EpisodeNamer, mediafiles.EpisodeDater
	t.Cleanup(func() { mediafiles.EpisodeNamer, mediafiles.EpisodeDater = namer, dater })
	mediafiles.EpisodeNamer = func(string, int, string) map[int]string { return map[int]string{1: "Faux"} }
	mediafiles.EpisodeDater = func(_ string, season int, _ string) []mediafiles.DatedName {
		if season != 1 {
			return nil
		}
		return []mediafiles.DatedName{{AirDay: "2009-10-15", English: "Five", Name: "Cinq"}}
	}
	ns := mediafiles.NamingDefaults()
	ns.TitleLanguage = "fr"
	target := ShowTarget{LibraryPath: t.TempDir(), FolderName: "Office", Show: mediafiles.TitleRef{Name: "Office", Kind: "show"},
		IDs: map[string]string{"tmdb": "1"}, DetailsSource: "tmdb", Order: mediafiles.OrderAired, ByOrder: true, Naming: &ns}
	eps := []Episode{{Ref: mediafiles.EpisodeRef{Season: 1, Episode: 5, AltSeason: 2, AltEpisode: 1, AirDay: "2009-10-15"}, Name: "Five"}}
	got := path.Base(target.episodePath(releasename.Result{}, "a.mkv", eps))
	if got != "Office - S02E01 - Cinq.mkv" {
		t.Fatalf("name %q", got)
	}
}
