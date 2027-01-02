package mediafiles

import (
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// vagueSpecialName says a special's name is too little to move a Release to
// hit. Specials often have general names ("Interview", "Christmas Special")
// that are also part of another's ("Interview with the Cast"), and a bare word
// ("Recap") says little against a number that names a special.
func vagueSpecialName(name string, numbered bool, hit int64, specials []EpisodeRef) bool {
	words := releasename.CleanName(name)
	if numbered && !strings.Contains(words, " ") {
		return true
	}
	return slices.ContainsFunc(specials, func(e EpisodeRef) bool {
		return e.ItemID != hit && strings.Contains(" "+releasename.CleanName(e.Name)+" ", " "+words+" ")
	})
}
