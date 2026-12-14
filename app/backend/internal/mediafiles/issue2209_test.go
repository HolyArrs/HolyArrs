package mediafiles

import (
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// The artist page words a ready-made set by its steps (#2209), so searches
// must go by the steps too: "Lossless first" with lossless turned off takes
// no FLAC.
func TestEditedLosslessFirstRefusesFLAC(t *testing.T) {
	rules := LosslessFirst()
	for i, s := range rules.Steps {
		rules.Steps[i].Allowed = s.Quality == "lossy_low"
	}
	rules.GoodEnoughAt = "lossy_low"
	for id, want := range map[string]string{"U01": "refused", "U04": "refused", "U06": "chosen"} {
		name := musicCase(t, id)
		p := releasename.Parse(name, releasename.Hints{Music: true})
		rel := ReleaseFacts{Name: name, Parse: p, Size: 40 << 20, Protocol: "torrent", PublishedAt: time.Now().Add(-time.Hour)}
		v := Judge(rel, SlotSet{Match: MatchTitle(p, musicLib), SlotIDs: []int64{7}, RuntimeMinutes: 45, Out: true}, rules)
		if v.Outcome != want {
			t.Errorf("%s: outcome %s, want %s: %+v", id, v.Outcome, want, v.Reasons)
		}
	}
}
