package mediafiles

import (
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// NameFits asks what MatchTitle(p, one Title) asks, whether it names that
// Title, for a whole library: the release name is read once here, not again
// for every Title.
func NameFits(p releasename.Result) func(TitleRef) bool {
	if p.IsMusic() || p.IsShow() {
		return func(t TitleRef) bool { return MatchTitle(p, []TitleRef{t}).Title != nil }
	}
	names := titleReadings(p)
	again, bracketed := readAgain(p.Original)
	head, native := nativeHead(p.Original)
	return func(t TitleRef) bool {
		if t.Kind == "show" || t.Kind == "artist" {
			return false
		}
		if d := t.Year - p.Year.Value; p.Year.Value != 0 && (d < -1 || d > 1) {
			return false
		}
		return slices.ContainsFunc(names, func(n string) bool { return nameMatch(&t, n) }) ||
			bracketed && again.names(&t) || native && nativeThenSubtitle(&t, head)
	}
}
