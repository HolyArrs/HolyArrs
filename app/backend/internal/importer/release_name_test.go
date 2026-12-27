package importer

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NameImports says what Plan says of a file carrying the release's name.
func TestNameImportsAgreesWithPlan(t *testing.T) {
	year := 1982
	ti := mediafiles.Title{ID: 1, Kind: "movie", Name: "The Thing", Year: &year, Aliases: []string{"La Cosa"}}
	tg := Target{TitleID: 1, TitleName: ti.Name, Aliases: OtherNames(ti), Year: year, SlotIDs: []int64{1}}
	for _, name := range []string{
		"The.Thing.1982.1080p.BluRay-GRP",
		"La Cosa (1982) 1080p BluRay-GRP",
		"Die Cosa (The Thing) (1982) 1080p-GRP",
		"Нечто.1982.1080p.BluRay-GRP",
		"Il.Corpo.1982.1080p.BluRay-GRP",
		"RiffTrax The Thing 1080p WEB-DL-GRP",
		"The.Thing.Called.Love.1993.1080p-GRP",
	} {
		tg.ReleaseName = name
		steps := Plan([]Candidate{{Path: name + ".mkv", Size: 4 << 30}}, tg)
		plan := len(steps) == 1 && steps[0].Method == "hardlink" && steps[0].Confidence >= MinConfidence
		if got := NameImports(name, ti, 4<<30); got != plan {
			t.Errorf("%s: NameImports %v, plan %v %v", name, got, plan, steps[0].Why)
		}
	}
}
