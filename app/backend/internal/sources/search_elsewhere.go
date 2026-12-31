package sources

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// missingEverywhere is the Job param of a search that takes only episodes no
// Version has.
const missingEverywhere = "missing_everywhere"

// markElsewhere marks the episodes another copy already covers, for such a
// search: they are neither searched nor filled, and a season pack holding them
// does not gain for every episode.
func (s *Searcher) markElsewhere(ctx context.Context, set *showSet, params map[string]any) error {
	if only, _ := params[missingEverywhere].(bool); !only {
		return nil
	}
	held, err := mediafiles.HeldItems(ctx, s.Store.Read(), set.ti.ID)
	if err != nil {
		return err
	}
	for i := range set.eps {
		set.eps[i].narrowed, set.eps[i].elsewhere = true, held[set.eps[i].it.ID]
	}
	return nil
}
