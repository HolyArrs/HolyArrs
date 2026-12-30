package importer

import (
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A special whose name is another special's is placed and named as
// that one.
func TestPlanPlacesSpecialByName3631(t *testing.T) {
	ns := mediafiles.NamingDefaults()
	ns.RenameOnImport = true
	special := func(n int, name string) Episode {
		return Episode{Ref: mediafiles.EpisodeRef{ItemID: int64(n), Episode: n, Name: name}, Name: name, SlotID: int64(10 + n), Wanted: true}
	}
	for _, rel := range []string{
		"Doctor.Who.S00E01.The.Runaway.Bride.1080p.WEB-GRP",
		"Doctor.Who.S00E09.The.Runaway.Bride.1080p.WEB-GRP",
	} {
		tgt := ShowTarget{LibraryPath: "/lib", FolderName: "Doctor Who", Show: mediafiles.TitleRef{Name: "Doctor Who"},
			Order: mediafiles.OrderAired, Naming: &ns, ReleaseName: rel,
			Episodes: []Episode{special(1, "The Christmas Invasion"), special(2, "The Runaway Bride")}}
		s := PlanEpisodes([]Candidate{{Path: "/dl/" + rel + ".mkv", Size: 1}}, tgt)[0]
		if s.Method != "hardlink" || !slices.Equal(s.TargetSlotIDs, []int64{12}) || !strings.Contains(s.TargetPath, "S00E02 - The Runaway Bride") {
			t.Errorf("%s: %s %v %s %v", rel, s.Method, s.TargetSlotIDs, s.TargetPath, s.Why)
		}
	}
}
