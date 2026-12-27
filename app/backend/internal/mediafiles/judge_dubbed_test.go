package mediafiles

import (
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A "Dubbed" name with no language word is not the original language (#2843).
func TestDubbedIsNotOriginal(t *testing.T) {
	out := time.Now().Add(-48 * time.Hour)
	judge := func(name, original string, wanted []string, synced bool) Verdict {
		title := library[0]
		title.OriginalLanguage = original
		r := dubRules(0)
		r.Language.Wanted = wanted
		if synced {
			r.Synced = &SyncedProfile{From: "import", App: "sonarr"}
		}
		p := releasename.Parse(name, releasename.Hints{})
		return Judge(ReleaseFacts{Name: name, Parse: p, Size: 4 << 30, PublishedAt: out},
			SlotSet{Match: Match{Title: &title, Conf: releasename.Sure, Detail: "test"}, SlotIDs: []int64{1}, RuntimeMinutes: 118, Out: true, OutSince: &out}, r)
	}
	const tail = ".1080p.WEB-DL.DDP5.1.H.265-QUILL"
	for _, c := range []struct {
		name, original string
		wanted         []string
		synced         bool
		refused        bool
	}{
		{"The.Lantern.Keepers.2021.Dubbed" + tail, "ja", nil, false, true},
		{"The.Lantern.Keepers.2021.Dubbed" + tail, "ja", []string{"ja"}, false, true},
		{"The.Lantern.Keepers.2021.Dubbed" + tail, "ja", nil, true, true},
		{"The.Lantern.Keepers.2021.Dubbed" + tail, "ja", []string{"en"}, false, false},
		{"The.Lantern.Keepers.2021.Dubbed" + tail, "en", nil, false, false},
		{"The.Lantern.Keepers.2021.Dubbed" + tail, "", nil, false, false},
		{"The.Lantern.Keepers.2021.DUAL.Dubbed" + tail, "ja", nil, false, false},
		{"The.Lantern.Keepers.2021" + tail, "ja", nil, false, false},
		{"The.Lantern.Keepers.2021.English.Dubbed" + tail, "ja", []string{"en"}, false, false},
	} {
		// The language reason alone: the Standard points also mark dubs down.
		v := judge(c.name, c.original, c.wanted, c.synced)
		if slices.ContainsFunc(v.Reasons, func(r Reason) bool { return r.Rule == "language" && r.Effect == "fail" }) != c.refused {
			t.Errorf("%s original %q wanted %v synced %v: %s %+v", c.name, c.original, c.wanted, c.synced, v.Outcome, v.Reasons)
		}
	}
}
