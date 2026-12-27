package library

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// taggedLookup is the name a movie folder is looked up by. When the folder's
// name has no id tag, the bracketed tag on the video that becomes the File
// decides, as Radarr names it: "8½ (1963)/8½ (1963) {tmdb-422}.mkv". Loose
// videos are looked up by their own names already.
func taggedLookup(root, folder string) string {
	if videoExt[strings.ToLower(path.Ext(folder))] || reTMDBTag.MatchString(path.Base(folder)) {
		return folder
	}
	v, ok := mainCandidateVideo(root, folder, nil, false)
	if !ok {
		return folder
	}
	tags := reIDTagParts.FindAllStringSubmatch(path.Base(v.Path), -1)
	for _, source := range []string{"tmdb", "imdb"} {
		for _, m := range tags {
			if strings.EqualFold(m[1], source) && TagID(m) != "" {
				return folder + " {" + source + "-" + strings.ToLower(m[2]) + "}"
			}
		}
	}
	return folder
}

// libraryFirst breaks a tie between equally good results: the one already in
// the Library, which this folder would come in as a copy of, goes first. When
// the Library holds none or several of them, or the folder would only add
// extra copies, the order stays.
func libraryFirst(ctx context.Context, db Reader, folderID int64, ms []AdoptMatch) {
	at := -1
	for i := 0; i < len(ms) && ms[i].Score >= MatchSure && ms[i].Score == ms[0].Score; i++ {
		id, err := TitleByTMDB(ctx, db, ms[i].TMDB)
		if err != nil || id == 0 {
			continue
		}
		here, err := database.Select[mediafiles.Version](ctx, db, "versions", "title_id = ? AND library_folder_id = ?", id, folderID)
		if err != nil || at >= 0 {
			return
		}
		if len(here) == 0 {
			at = i
		}
	}
	if at > 0 {
		m := ms[at]
		copy(ms, slices.Insert(slices.Delete(slices.Clone(ms), at, at+1), 0, m))
	}
}
