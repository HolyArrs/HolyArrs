package importer

import (
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bySeasonName matches a file that names its show with a season's name
// ("Show Rising - 03") to the show. A name with a year or with no episode
// ("Show Rising (2019)") may well be a movie, so it matches nothing.
func bySeasonName(f *ByHandFile, refs []mediafiles.TitleRef) mediafiles.Match {
	p := mediafiles.ParseForLibrary(filepath.Base(f.Path), releasename.Hints{Size: f.Size, Show: true}, refs)
	if !p.IsShow() || mediafiles.IsPack(p) || p.Year.Value > 0 {
		return mediafiles.Match{}
	}
	return mediafiles.MatchTitle(p, refs)
}
