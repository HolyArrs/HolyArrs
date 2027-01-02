package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A general or short special name does not overrule a number, and does not
// place a file that could be either of two specials.
func TestSpecialNameTooLittle3631(t *testing.T) {
	special := func(n int, name string) EpisodeRef {
		return EpisodeRef{ItemID: int64(n), Episode: n, Name: name}
	}
	interviews := []EpisodeRef{special(2, "Interview"), special(5, "Interview with Tom Baker")}
	christmas := []EpisodeRef{special(1, "Christmas Special"), special(3, "Series 3 Christmas Special")}
	dated := []EpisodeRef{special(1, "Christmas Special"), special(2, "Christmas Special 2011")}
	plain := []EpisodeRef{special(1, "Special"), special(2, "Recap"), special(4, "Making of Season 2")}
	other := []EpisodeRef{special(1, "The Christmas Invasion"), special(2, "Christmas Carol"),
		special(3, "Confidential: The Making Of"), special(4, "For the Title: A Beginning")}
	longer := []EpisodeRef{special(1, "The Christmas Invasion"), special(2, "The Runaway Bride"), special(3, "The Runaway Bride Confidential")}
	for _, c := range []struct {
		eps  []EpisodeRef
		name string
		want string // label, or "" for waiting
	}{
		// A: both of a pack keep their numbers.
		{interviews, "X.S00E02.Interview.1080p", "S00E02"},
		{interviews, "X.S00E05.Interview.1080p", "S00E05"},
		// B: either of two; the number names none.
		{christmas, "X.S03E00.Christmas.Special.1080p", ""},
		// C
		{[]EpisodeRef{special(1, "Interview"), special(2, "Interview with Tom Baker")}, "X.S00E02.Interview.1080p", "S00E02"},
		// D
		{dated, "X.S00E02.Christmas.Special.1080p", "S00E02"},
		// A bare word against a number that names a special.
		{plain, "X.S00E04.Special.1080p", "S00E04"},
		{plain, "X.S00E04.Recap.1080p", "S00E04"},
		// One word places nothing, also where the number names none.
		{plain, "X.S02E00.Recap.1080p", ""},
		{other, "X.S00E01.Confidential.1080p", "S00E01"},
		// Two words and no other special holding them: the name decides, also
		// where the number names none (it waited before).
		{other, "X.S00E01.Christmas.Carol.1080p", "S00E02"},
		{other, "X.S02E00.Christmas.Carol.1080p", "S00E02"},
		// The part before a colon counts as the name.
		{other, "X.S00E01.For.the.Title.1080p", "S00E04"},
		// The other side of the rule: a full name that a longer special's name
		// also holds leaves the number standing, and waits where it names none.
		{longer, "X.S00E01.The.Runaway.Bride.1080p", "S00E01"},
		{longer, "X.S00E09.The.Runaway.Bride.1080p", ""},
	} {
		got, why := MatchEpisodes(releasename.Parse(c.name, releasename.Hints{Show: true}), OrderAired, c.eps)
		label := ""
		if len(got) == 1 {
			label = got[0].Label()
		}
		if label != c.want {
			t.Errorf("%s: %q (%s), want %q", c.name, label, why, c.want)
		}
	}
}
