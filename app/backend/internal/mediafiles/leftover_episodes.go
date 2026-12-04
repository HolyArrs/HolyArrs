package mediafiles

import (
	"context"
	"path"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// LeftoverEpisodes is the season and episode numbers the names of a
// Version's leftover files give: videos found in its folder that fill no
// episode and that nobody dismissed. Such a file may well be that episode
// (in another language, or named by another numbering), so an automatic
// search leaves the episode alone until a person matches or dismisses it,
// rather than download a second copy beside it.
func LeftoverEpisodes(ctx context.Context, q database.Lister, versionID int64) (map[[2]int]bool, error) {
	fs, err := database.Select[File](ctx, q, "files", `version_id = ? AND origin = 'found' AND state = 'present'
		AND role = 'main' AND leftover_dismissed = 0`, versionID)
	if err != nil {
		return nil, err
	}
	out := map[[2]int]bool{}
	for _, f := range fs {
		if len(f.SlotIDs) > 0 {
			continue
		}
		base := path.Base(f.RelativePath)
		p := releasename.Parse(strings.TrimSuffix(base, path.Ext(base)), releasename.Hints{Size: f.Size, Show: true})
		if p.Show == nil || len(p.Show.Seasons) != 1 {
			continue
		}
		for _, e := range p.Show.Episodes {
			out[[2]int{p.Show.Seasons[0], e}] = true
		}
	}
	return out, nil
}
