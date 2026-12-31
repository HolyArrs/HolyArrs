package importer

import (
	"cmp"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// addEpisodes notes the episodes in the file at path, in order and once each.
// A side file two videos share has the episodes of both.
func addEpisodes(to map[string][]CheckEpisode, path string, holds []mediafiles.EpisodeRef) {
	if len(holds) == 0 {
		return
	}
	eps := to[path]
	for _, e := range holds {
		eps = append(eps, CheckEpisode{Season: e.Season, Episode: e.Episode})
	}
	slices.SortFunc(eps, func(a, b CheckEpisode) int {
		return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Episode, b.Episode))
	})
	to[path] = slices.Compact(eps)
}
