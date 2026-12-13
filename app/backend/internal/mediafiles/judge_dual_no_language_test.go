package mediafiles

import (
	"strings"
	"testing"
	"time"
)

// TestDualNoLanguageNotOriginal: DUAL or MULTi with no language word
// says the release has more than one audio language, so it is not read as
// the original language alone (#797). It gets a warning while the original
// language is acceptable or wanted. A profile that turned the original off
// and does not want it has nothing that confirms a wanted language (#1789).
func TestDualNoLanguageNotOriginal(t *testing.T) {
	now := time.Now().Add(-48 * time.Hour)
	for _, ok := range []bool{true, false} {
		r := dubRules(0)
		r.Language.OriginalOK = ok
		for _, name := range []string{
			"The.Lantern.Keepers.2021.DUAL.1080p.WEB-DL.DDP5.1.H.265-QUILL",
			"The.Lantern.Keepers.2021.MULTi.1080p.WEB-DL.DDP5.1.H.265-QUILL",
		} {
			v := judgeDub(name, r, now, true, nil)
			want := "warn"
			if !ok {
				want = "fail"
			}
			found := false
			for _, x := range v.Reasons {
				if x.Rule == "language" && x.Effect == want && strings.HasPrefix(x.Detail, "dual or multi audio") {
					found = true
				}
			}
			if !found || (v.Outcome == "refused") == ok {
				t.Fatalf("%s original ok=%v: %s %+v", name, ok, v.Outcome, v.Reasons)
			}
		}
	}
}
