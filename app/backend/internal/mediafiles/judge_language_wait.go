package mediafiles

import (
	"fmt"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// languageWait holds a Release that passed only on the original language
// while the rules want other languages and set a language wait: it
// waits WaitDays from when the Title came out (else from when the Release
// was posted). A person's own search skips the wait. It reports whether
// the Release is held.
func (v *Verdict) languageWait(rel ReleaseFacts, rules PickRulesBody, set SlotSet) bool {
	days := rules.Language.WaitDays
	if days <= 0 || !v.originalOnly {
		return false
	}
	if set.HandSearch {
		v.add("wait", "language_skipped", "pass", "language wait skipped: a person searched for this", 0)
		return false
	}
	from := rel.PublishedAt
	if set.OutSince != nil && !set.OutSince.IsZero() {
		from = *set.OutSince
	}
	until := from.Add(time.Duration(days) * 24 * time.Hour)
	if time.Now().Before(until) {
		v.HoldUntil = &until
		v.Passed, v.Outcome = true, "held"
		v.add("wait", "language_hold", "hold", fmt.Sprintf("only the original language; held until %s (%d day wait for a wanted language)", until.UTC().Format(time.RFC3339), days), 0)
		return true
	}
	v.add("wait", "language_over", "pass", "language wait is over; the original language is taken", 0)
	return false
}

// meetsLanguage reports whether a file satisfies the rules' wanted language
// requirement. When no language is wanted or no language can be told, it
// counts as satisfied. A file with no audio facts and no language word in its
// name is read as being in its title's original language (languagesOf), so
// it misses a wanted language until it is probed when that original
// language is another one.
func meetsLanguage(p releasename.Result, rules PickRulesBody) bool {
	want := rules.Language.Wanted
	if len(want) == 0 {
		return true
	}
	langs := languagesOf(p)
	if len(langs) == 0 {
		return true
	}
	for _, l := range langs {
		if containsLanguage(want, l) {
			return true
		}
		if rules.Language.OriginalOK && p.OriginalLanguage != "" && SameLanguage(l, p.OriginalLanguage) {
			return true
		}
	}
	return false
}

// meetsMustHave reports whether a library file holds the Must-have traits
// that read its subtitle languages. A Release is only checked for them in
// the search once its subtitles are known, which is never, so the file
// decides after import: one with no known English subtitles is not good
// enough, and a Release replaces it for them only when it lists them.
// Other Must-have traits are checked on the Release's name, which a file
// was already chosen by, so they never hold a file back here.
func meetsMustHave(p releasename.Result, rules PickRulesBody) bool {
	for _, trait := range rules.MustHave {
		if !readsSubtitles(trait) {
			continue
		}
		if hit, known, _ := traitMatchesKnown(trait, p); !known || !hit {
			return false
		}
	}
	return true
}

func mustHaveUpgrade(rel releasename.Result, rules PickRulesBody, cur *Current) bool {
	return cur != nil && cur.parse != nil && !meetsMustHave(*cur.parse, rules) && meetsMustHave(rel, rules)
}

// languageUpgrade says whether a Release replaces a current file that lacks
// the rules' wanted languages, either because the current file misses a
// mandatory language requirement or because the rules set a language wait.
func languageUpgrade(rel releasename.Result, rules PickRulesBody, cur *Current) bool {
	want := rules.Language.Wanted
	if len(want) == 0 || cur == nil || cur.parse == nil {
		return false
	}
	p := *cur.parse
	if p.OriginalLanguage == "" {
		p.OriginalLanguage = rel.OriginalLanguage
	}
	hasWanted := func(langs []string) bool {
		return slices.ContainsFunc(langs, func(l string) bool { return containsLanguage(want, l) })
	}
	if !meetsLanguage(p, rules) {
		if hasWanted(rel.Languages) {
			return true
		}
		if rules.Language.OriginalOK && rel.OriginalLanguage != "" &&
			((len(rel.Languages) == 0 && !rel.Has("dual") && !rel.Has("multi")) ||
				slices.ContainsFunc(rel.Languages, func(l string) bool { return SameLanguage(l, rel.OriginalLanguage) }) ||
				(len(rel.Languages) > 0 && rel.MoreAudio())) {
			return true
		}
		return false
	}
	if rules.Language.WaitDays <= 0 || !rules.Language.OriginalOK {
		return false
	}
	if !hasWanted(rel.Languages) {
		return false
	}
	langs := languagesOf(p)
	return len(langs) > 0 && !hasWanted(langs)
}
