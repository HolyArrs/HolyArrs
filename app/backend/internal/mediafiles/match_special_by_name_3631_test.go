package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// Sources number specials apart, so the name in the release says which
// one it is, as for a regular episode.
func TestMatchSpecialByName3631(t *testing.T) {
	eps := []EpisodeRef{
		{ItemID: 1, Season: 0, Episode: 1, Name: "The Christmas Invasion"},
		{ItemID: 2, Season: 0, Episode: 2, Name: "The Runaway Bride"},
		{ItemID: 3, Season: 0, Episode: 3, Name: "TBA"},
		{ItemID: 4, Season: 0, Episode: 4, Name: "Children in Need"},
		{ItemID: 5, Season: 0, Episode: 5, Name: "Children in Need"},
		{ItemID: 11, Season: 1, Episode: 1, Name: "Rose"},
	}
	for _, c := range []struct {
		name   string
		want   string // label, or "" for no match
		byName bool
	}{
		// The number is another special's, or none's: the name places it.
		{"Doctor.Who.S00E01.The.Runaway.Bride.1080p.WEB-GRP", "S00E02", true},
		{"Doctor.Who.S00E09.The.Runaway.Bride.1080p.WEB-GRP", "S00E02", true},
		{"Doctor.Who.S02E00.The.Runaway.Bride.1080p.WEB-GRP", "S00E02", true},
		{"Doctor.Who.0x01.The.Runaway.Bride.1080p.WEB-GRP", "S00E02", true},
		// The name agrees, is missing, or is no episode's: by number.
		{"Doctor.Who.S00E02.The.Runaway.Bride.1080p.WEB-GRP", "S00E02", false},
		{"Doctor.Who.S00E01.1080p.WEB-GRP", "S00E01", false},
		{"[Grp] Doctor Who - OVA 02 [1080p]", "S00E02", false},
		{"Doctor.Who.S00E01.Behind.the.Scenes.1080p.WEB-GRP", "S00E01", false},
		// A stand-in name, or one two specials share: by number.
		{"Doctor.Who.S00E03.The.Runaway.Bride.1080p.WEB-GRP", "S00E03", false},
		{"Doctor.Who.S00E01.Children.in.Need.1080p.WEB-GRP", "S00E01", false},
		// A special never goes to a regular episode of that name.
		{"Doctor.Who.S00E01.Rose.1080p.WEB-GRP", "S00E01", false},
		{"Doctor.Who.S00E09.Rose.1080p.WEB-GRP", "", false},
	} {
		p := releasename.Parse(c.name, releasename.Hints{Show: true})
		got, why := MatchEpisodes(p, OrderAired, eps)
		label := ""
		if len(got) == 1 {
			label = got[0].Label()
		} else if len(got) > 1 {
			label = "many"
		}
		if label != c.want {
			t.Errorf("%s: %q (%s), want %q", c.name, label, why, c.want)
			continue
		}
		if len(got) == 1 && ByName(p, got[0]) != c.byName {
			t.Errorf("%s: by name %v, want %v", c.name, !c.byName, c.byName)
		}
	}

	p := releasename.Parse("Doctor.Who.S00E01E02.The.Runaway.Bride.1080p.WEB-GRP", releasename.Hints{Show: true})
	if got, why := MatchEpisodes(p, OrderAired, eps); len(got) != 2 {
		t.Errorf("two specials in one file: %v (%s)", got, why)
	}
}
