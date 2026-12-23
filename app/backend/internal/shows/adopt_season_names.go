package shows

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// nameRef is the show as the file name reader takes it: its names and the
// real names of its seasons.
func nameRef(sh metadata.Show) mediafiles.TitleRef {
	ref := mediafiles.TitleRef{Name: sh.Name, Aliases: sh.OtherNames, Year: sh.Year, Kind: "show", SeasonNames: map[int]string{}}
	for _, se := range sh.Seasons {
		if se.Number > 0 && mediafiles.RealSeasonName(se.Name) {
			ref.SeasonNames[se.Number] = se.Name
		}
	}
	return ref
}

// storedSeasons are the seasons of a show in the Library that have a name of
// their own.
func storedSeasons(ctx context.Context, db library.Reader, titleID int64) []metadata.Season {
	var out []metadata.Season
	for n, name := range mediafiles.SeasonNamesOfTitle(ctx, db, titleID) {
		out = append(out, metadata.Season{Number: n, Name: name})
	}
	return out
}
