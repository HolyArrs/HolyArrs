package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A word list brought from a release profile is a name trait: in Never it
// refuses a Release with any of its words, and in Must have it lets only a
// Release with one of them through. Plain words fit anywhere in the name
// and a /pattern/ is read as written.
func TestWordListTraitsRefuseAndRequire(t *testing.T) {
	SetOwnTraits([]OwnTrait{
		{Meta: database.Meta{ID: 1}, Name: "Block AI Upscales", Match: "name", Source: "import", Specs: []OwnSpec{
			{Name: "ai upscale", Kind: "name", Value: `ai[ ._-]upscale`},
			{Name: "uprez", Kind: "name", Value: `uprez`},
		}},
		{Meta: database.Meta{ID: 2}, Name: "Needs x265", Match: "name", Source: "import", Specs: []OwnSpec{
			{Name: "x265", Kind: "name", Value: `x265`},
			{Name: "hevc", Kind: "name", Value: `hevc`},
		}},
	})
	t.Cleanup(func() { SetOwnTraits(nil) })

	rules := GoodEveryday()
	rules.Never = append(rules.Never, OwnTraitKey(1))
	rules.MustHave = append(rules.MustHave, OwnTraitKey(2))

	cases := []struct {
		name    string
		refused string
		fits    bool
	}{
		{"Blade Trinity (2004) BluRay 2160p AI Upscale DTS-HD MA 6 1 10Bit x265-ZAX", "never", false},
		{"Blade.Trinity.2004.2160p.BluRay.AI.Upscale.x265-ZAX", "never", false},
		{"Blade.Trinity.2004.2160p.BluRay.UpRez.x265-ZAX", "never", false},
		{"Blade.Trinity.2004.1080p.BluRay.x265-ZAX", "", true},
		{"Blade.Trinity.2004.1080p.BluRay.H264-ZAX", "must", false},
		{"Blade.Trinity.2004.1080p.BluRay.HEVC-ZAX", "", true},
	}
	title := TitleRef{ID: 1, Name: "Blade Trinity", Year: 2004, OriginalLanguage: "en"}
	for _, c := range cases {
		p := releasename.Parse(c.name, releasename.Hints{})
		v := Judge(ReleaseFacts{Name: c.name, Parse: p, Size: 6 << 30, Protocol: "torrent", Seeders: ptr(50)}, SlotSet{
			Match: Match{Title: &title, Conf: releasename.Sure, Detail: "test"}, SlotIDs: []int64{1}, RuntimeMinutes: 120, Out: true, MinSeeders: ptr(1),
		}, rules)
		refusedBy := ""
		switch {
		case hasFail(v, "hard", "never:"):
			refusedBy = "never"
		case hasFail(v, "hard", "must_have:"):
			refusedBy = "must"
		}
		if c.fits && refusedBy != "" || !c.fits && refusedBy != c.refused {
			t.Errorf("%s: refused by %q, want %q (reasons %+v)", c.name, refusedBy, c.refused, v.Reasons)
		}
	}
}
