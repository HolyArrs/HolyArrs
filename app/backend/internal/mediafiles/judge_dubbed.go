package mediafiles

import (
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// DubbedAway reports a name that says "dubbed" and names no language, for a
// title whose original language is known and not English: its audio is then not
// the original, so the original is not assumed (#2843). DUAL and MULTi keep
// their own reading.
func DubbedAway(p releasename.Result, original string) bool {
	return p.Has("dubbed") && !p.Has("dual") && !p.Has("multi") && !p.Has("original") && original != "" && !SameLanguage(original, "en")
}

// dubbed judges a DubbedAway name's language: it can only be what is wanted
// when the rules want a language other than the original.
func (v *Verdict) dubbed(r LanguageRule, original string) {
	if slices.ContainsFunc(r.Wanted, func(l string) bool { return !SameLanguage(l, original) }) {
		v.add("hard", "language", "warn", "dubbed, with no language named; audio languages get checked at import", 0)
		return
	}
	v.add("hard", "language", "fail", "dubbed, with no language named, so not the original language, "+LanguageName(original), 0)
}
