package importer

import (
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bySeasonName matches a file that names its show with a season's name
// ("Show Rising - 03") to the show. Only a name that needs the season's name
// to match counts, and one with a year or with no clear episode number ("Show
// Rising 3 1080p") may well be a movie, so it matches nothing.
func bySeasonName(f *ByHandFile, refs []mediafiles.TitleRef) mediafiles.Match {
	name, h := filepath.Base(f.Path), releasename.Hints{Size: f.Size, Show: true}
	plain, p := releasename.Parse(name, h), mediafiles.ParseForLibrary(name, h, refs)
	if !p.IsShow() || mediafiles.IsPack(p) || p.Year.Value > 0 || plain.Year.Value > 0 || !plain.IsShow() && p.Fix == 0 ||
		mediafiles.MatchTitle(plain, refs).Title != nil {
		return mediafiles.Match{}
	}
	return mediafiles.MatchTitle(p, refs)
}

// EpisodeFileNames is the names of the videos among files that are episodes,
// not samples, previews or other extras.
func EpisodeFileNames(files []Candidate) []string {
	var out []string
	for _, c := range files {
		name := filepath.Base(filepath.FromSlash(c.Path))
		if videoExt[candidateExt(c.Path)] && !extraName(c.Path) && !strings.Contains(strings.ToLower(name), "preview") &&
			!isSample(c.Path, releasename.Parse(name, releasename.Hints{Size: c.Size, Show: true})) {
			out = append(out, name)
		}
	}
	return out
}
