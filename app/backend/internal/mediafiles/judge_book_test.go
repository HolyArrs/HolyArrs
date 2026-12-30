package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// A movie made from a book has the book's name, and the same one often comes
// out in the same year; its releases are the movie's.
func TestMovieReleaseIsNotABook(t *testing.T) {
	p := releasename.Parse("Paper.Lantern.2019.1080p.BluRay.x264-GRP", releasename.Hints{})
	book := TitleRef{ID: 1, Name: "Paper Lantern", Year: 2019, Kind: "book"}
	movie := TitleRef{ID: 2, Name: "Paper Lantern", Year: 2019, Kind: "movie"}
	if m := MatchTitle(p, []TitleRef{book, movie}); m.Title == nil || m.Title.ID != 2 {
		t.Errorf("with the movie there: %+v", m)
	}
	if m := MatchTitle(p, []TitleRef{book}); m.Title != nil {
		t.Errorf("the book took the release of a movie: %+v", m)
	}
	if NameFits(p)(book) {
		t.Error("the name fits the book")
	}
}
