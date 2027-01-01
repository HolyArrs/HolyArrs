package library

import (
	"context"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A movie brought in from files already on disk starts as Never clean up when
// the Movies default says so, and only then: a big library brought in at once
// is what the switch is for.
func TestAdoptUsesTheNeverCleanUpDefault(t *testing.T) {
	on := KindDefaults{NeverCleanUp: true}
	for name, c := range map[string]struct {
		d    TitleDefaults
		keys []string
		want bool
	}{
		"nothing saved":     {},
		"on for movies":     {TitleDefaults{Movie: on}, []string{"movie_never_clean_up"}, true},
		"off for movies":    {TitleDefaults{}, []string{"movie_never_clean_up"}, false},
		"on for shows only": {TitleDefaults{Show: on}, []string{"show_never_clean_up"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			if c.keys != nil {
				if err := SetTitleDefaults(context.Background(), s, c.d, c.keys, domain.System); err != nil {
					t.Fatal(err)
				}
			}
			title, _ := adoptDune(t, s, duneChoice)
			if keep, err := mediafiles.TitleKeep(context.Background(), s.Read(), title.ID); err != nil || keep != c.want {
				t.Fatalf("never clean up = %v (%v), want %v", keep, err, c.want)
			}
		})
	}
}
