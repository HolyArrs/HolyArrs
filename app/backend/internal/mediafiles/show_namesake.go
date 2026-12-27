package mediafiles

import (
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// CouldBeShow says a Release matched to the show t could as well be other's:
// its name gives no year and is one of other's names too. A year mark in
// other's name ("Show (2023)") does not help, as the Release leaves it out; a
// country mark does, as Releases of such a show carry it ("The Office US"), so
// "The Office" is the plain-named show's. A name that is t's main one is not
// other's when other only has it among its other names, which are many and
// loose. A Release posted before other began is not other's.
func CouldBeShow(p releasename.Result, t, other TitleRef, posted time.Time) bool {
	if p.Year.Value > 0 && t.Year > 0 || other.Year > 0 && !posted.IsZero() && posted.Year() < other.Year {
		return false
	}
	if MatchRelease(p, []TitleRef{other}).Title == nil {
		return false
	}
	name := releasename.CleanName(p.Title.Value)
	called := func(t TitleRef) bool { return nameMatch(&t, name) || tagYear(&t, name) > 0 }
	if called(TitleRef{Name: t.Name}) && !called(TitleRef{Name: other.Name}) {
		return false
	}
	return called(other) || !nameMatch(&t, name)
}
