package subtitles

import (
	"context"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Shows follow the default languages until they get a list of their own; an
// empty list of their own means shows want nothing.
func TestWishFor_ShowsOwnDefaultLanguages(t *testing.T) {
	f := newFix(t)
	ctx, db := context.Background(), f.st.Read()
	wishAll(t, f, Want{Language: "en"}, Want{Language: "hr"})
	save := func(shows []Want) {
		t.Helper()
		s := ReadSettings(ctx, db)
		s.ShowLanguages = shows
		if err := SaveSettings(ctx, f.st, s, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	check := func(movie, show int) {
		t.Helper()
		m, err := WishFor(ctx, db, f.movie, f.movieVer, f.movieItem)
		if err != nil || len(m.Wants) != movie || m.From != FromDefault {
			t.Fatalf("movie: %+v %v", m, err)
		}
		s, err := WishFor(ctx, db, f.show, f.showVer, f.ep1)
		if err != nil || len(s.Wants) != show || s.From != FromDefault {
			t.Fatalf("show: %+v %v", s, err)
		}
	}
	check(2, 2)
	save([]Want{{Language: "en"}})
	check(2, 1)
	save([]Want{})
	check(2, 0)
	if got := ReadSettings(ctx, db).ShowLanguages; got == nil {
		t.Fatal("an empty list of their own must not turn back into following")
	}
	save(nil)
	check(2, 2)
	s := ReadSettings(ctx, db)
	s.ShowLanguages = []Want{{Language: "nope!"}}
	if err := SaveSettings(ctx, f.st, s, domain.System); err == nil {
		t.Fatal("a bad language was saved")
	}
}
