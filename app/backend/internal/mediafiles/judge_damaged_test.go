package mediafiles

import (
	"testing"
	"time"
)

// A file reported damaged gives way to a Release as good, also once it is good
// enough; a lower one and the same release stay refused.
func TestJudge_DamagedFile(t *testing.T) {
	const have = "Copper.Valley.S01E01.1080p.WEB-DL.DDP5.1.H.264-QUILL"
	pointsFirst, oldApp := GoodEveryday(), GoodEveryday()
	pointsFirst.Order = "points_then_quality"
	oldApp.Synced = &SyncedProfile{From: SourceArrAPI}
	for _, c := range []struct {
		name, rel string
		rules     PickRulesBody
		want      string // "" when it stays refused
		without   string // the code a file that is not damaged gives
	}{
		{"as good", "Copper.Valley.S01E01.1080p.WEB-DL.DDP5.1.H.264-FLUX", GoodEveryday(), "better.damaged", "better.good_enough_already"},
		{"higher step", "Copper.Valley.S01E01.1080p.BluRay.x264-FLUX", GoodEveryday(), "better.damaged", "better.good_enough_already"},
		{"fewer points", "Copper.Valley.S01E01.1080p.WEB-DL.H.264-FLUX", GoodEveryday(), "", "better.good_enough_already"},
		{"lower step", "Copper.Valley.S01E01.720p.WEB-DL.DDP5.1.H.264-FLUX", GoodEveryday(), "", "better.lower_step"},
		{"same release", have, GoodEveryday(), "", "better.same_release"},
		{"points first, as good", "Copper.Valley.S01E01.1080p.WEB-DL.DDP5.1.H.264-FLUX", pointsFirst, "better.damaged", "better.good_enough_already"},
		{"points first, higher step with fewer points", "Copper.Valley.S01E01.1080p.BluRay.x264-FLUX", pointsFirst, "", "better.good_enough_already"},
		{"old app rules, as good", "Copper.Valley.S01E01.1080p.WEB-DL.DDP5.1.H.264-FLUX", oldApp, "better.damaged", "better.not_better"},
		{"old app rules, fewer points", "Copper.Valley.S01E01.1080p.WEB-DL.H.264-FLUX", oldApp, "", "better.not_better"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cur := CurrentOfOwnedFile(File{Size: 1200 * mb, AddedAt: time.Now()}, have, Version{}, Title{}, c.rules)
			if _, v := policyJudge(c.rel, c.rules, nil, &cur); v.Passed || !hasReason(v, c.without) {
				t.Fatalf("not damaged: %s", dump(v))
			}
			cur = CurrentOfOwnedFile(File{Size: 1200 * mb, AddedAt: time.Now(), MediaInfo: map[string]any{DamagedKey: true}}, have, Version{}, Title{}, c.rules)
			_, v := policyJudge(c.rel, c.rules, nil, &cur)
			if v.Passed != (c.want != "") || c.want != "" && !hasReason(v, c.want) {
				t.Fatalf("damaged: want %q: %s", c.want, dump(v))
			}
		})
	}
}
