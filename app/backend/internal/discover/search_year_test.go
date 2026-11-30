package discover

import (
	"context"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestWithYearMoviesYearFirst(t *testing.T) {
	mv := func(id string, y int) metadata.Movie {
		return metadata.Movie{Name: "m" + id, Year: y, IDs: map[string]string{"tmdb": id}}
	}
	find := func(_ context.Context, name string, year int) ([]metadata.Movie, error) {
		if name != "Strike" || year != 2017 {
			t.Fatalf("asked %q %d", name, year)
		}
		return []metadata.Movie{mv("2", 2001), mv("3", 2017), mv("1", 1999)}, nil
	}
	got := WithYearMovies(context.Background(), find, "Strike 2017", 0, []metadata.Movie{mv("1", 1999)})
	ids := ""
	for _, m := range got {
		ids += m.IDs["tmdb"]
	}
	if ids != "312" {
		t.Fatalf("order = %s, want 312", ids)
	}
	if n := len(WithYearMovies(context.Background(), find, "Strike", 0, nil)); n != 0 {
		t.Fatalf("no year: %d", n)
	}
}
