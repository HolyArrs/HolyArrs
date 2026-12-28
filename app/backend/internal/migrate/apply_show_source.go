package migrate

import (
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// maxTVDBTries is how often a show waits for TheTVDB (the metadata server has
// an hourly allowance for it) before it comes in on the default source. The waits
// of a move (library.AdoptWaitRound) go on longer than that.
const maxTVDBTries = 4

// sourceWithFiles is the details source a show whose files are here comes in
// on, "" for this server's default. Sonarr names files, and asks for releases,
// by TheTVDB's numbers. Where the default source gives some of those numbers
// to other episodes, the show follows TheTVDB, so that a number means one
// episode everywhere. It does so only when TheTVDB's answer is the list Sonarr
// had, names included: the metadata server gives some shows' names in their
// original language only. An error is the metadata server being busy: the show
// is tried again later (noWait), and at last comes in on the default source.
func (r *run) sourceWithFiles(id string, t *TitlePlan) (string, error) {
	if !strings.HasPrefix(id, "tvdb:") || len(t.numbering) == 0 || r.importSource(id, "") != "tvdb" {
		return "", nil
	}
	defs, err := library.ReadShowDefaults(r.ctx, r.m.Store.Read())
	if err != nil || defs.Source == "tvdb" {
		return "", nil
	}
	svc := shows.New(r.m.Library)
	here, err := svc.LookupShow(r.ctx, id, defs.Source)
	if err != nil || here.Source == "tvdb" || !library.NumbersDiffer(shows.ListedEpisodes(here), t.numbering, r.m.now().Format("2006-01-02")) {
		return "", nil // adopting asks the same and reports an error itself
	}
	there, err := svc.LookupShow(r.ctx, id, "tvdb")
	if err != nil {
		if r.noWait && library.AdoptWaitable(err) && r.tvdbTries[id] < maxTVDBTries {
			if r.tvdbTries == nil {
				r.tvdbTries = map[string]int{}
			}
			r.tvdbTries[id]++
			return "", err
		}
		return "", nil
	}
	if there.Source != "tvdb" || !library.ListAgrees(shows.ListedEpisodes(there), t.numbering) {
		return "", nil
	}
	return "tvdb", nil
}
