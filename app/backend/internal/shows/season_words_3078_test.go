package shows

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// The names a person gives a season are kept, shown with the season, and
// checked against the show's other seasons.
func TestSetSeasonWords(t *testing.T) {
	svc, s, id, _, _, _ := tickShow(t)
	ctx := context.Background()
	words := func(n int) []string {
		ss, err := Seasons(ctx, s.Read(), id, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return ss[slices.IndexFunc(ss, func(x SeasonSummary) bool { return x.Number == n })].OtherNames
	}
	if got := words(2); len(got) != 0 {
		t.Fatalf("a new season has names %v", got)
	}
	if err := svc.SetSeasonWords(ctx, id, 2, []string{" Big  Bang Mission ", ""}, domain.System); err != nil || !slices.Equal(words(2), []string{"Big Bang Mission"}) {
		t.Fatalf("%v, names %v", err, words(2))
	}
	if err := svc.SetSeasonWords(ctx, id, 1, []string{"big bang mission"}, domain.System); !errors.Is(err, library.ErrBadSeasonWords) || len(words(1)) != 0 {
		t.Errorf("another season's name: %v, %v", err, words(1))
	}
	if err := svc.SetSeasonWords(ctx, id, 9, []string{"Big Bang"}, domain.System); !errors.Is(err, library.ErrNoSuchSeason) {
		t.Errorf("a season the show lacks: %v", err)
	}
	if err := svc.SetSeasonWords(ctx, id, 2, nil, domain.System); err != nil || len(words(2)) != 0 {
		t.Errorf("clearing: %v, %v", err, words(2))
	}
}
