package requests

import (
	"context"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

type olAskStub struct {
	books   map[string]metadata.Book
	authors map[string]metadata.BookAuthor
}

func (s *olAskStub) SourceKind() string { return metadata.OpenLibrarySource }
func (s *olAskStub) Book(_ context.Context, id, _ string) (metadata.Book, error) {
	if b, ok := s.books[id]; ok {
		b.Source = metadata.OpenLibrarySource
		return b, nil
	}
	return metadata.Book{}, metadata.ErrNotFound
}
func (s *olAskStub) BookBy(ctx context.Context, site, value, lang string) (metadata.Book, error) {
	if site == "openlibrary" {
		return s.Book(ctx, value, lang)
	}
	return metadata.Book{}, metadata.ErrNotFound
}
func (s *olAskStub) Search(context.Context, metadata.BookQuery) (metadata.BookPage, error) {
	return metadata.BookPage{}, nil
}
func (s *olAskStub) Cover(metadata.Book) string       { return "" }
func (s *olAskStub) Photo(metadata.BookAuthor) string { return "" }
func (s *olAskStub) Author(_ context.Context, id string, _ int) (metadata.BookAuthor, error) {
	if a, ok := s.authors[id]; ok {
		a.Source = metadata.OpenLibrarySource
		return a, nil
	}
	return metadata.BookAuthor{}, metadata.ErrNotFound
}
func (s *olAskStub) Series(context.Context, string) (metadata.BookSeries, error) {
	return metadata.BookSeries{}, metadata.ErrBookSeriesUnavailable
}

func TestOpenLibraryBookAskJoinOpenStateAndAuthorFollow(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", startup.Books)
	r := bookRig(t)
	ctx := context.Background()

	fog := metadata.Book{
		ID:             "OL900077W",
		Source:         metadata.OpenLibrarySource,
		Title:          "The Fog Signal",
		FirstPublished: "2024-01-01",
		Authors:        []metadata.BookAuthorName{{ID: "OL900001A", Name: "Mara Ellwood"}},
		IDs:            map[string]string{"openlibrary": "OL900077W"},
		Editions: []metadata.BookEdition{
			{ID: "OL50077M", Format: metadata.BookEbook, Title: "The Fog Signal", ISBNs: []string{"9780001770016"}},
		},
	}
	r.svc.Library.Books = &olAskStub{
		books:   map[string]metadata.Book{"OL900077W": fog},
		authors: map[string]metadata.BookAuthor{"OL900001A": {ID: "OL900001A", Name: "Mara Ellwood"}},
	}

	// First member asks for an Open Library book.
	res1, err := r.svc.AskBook(ctx, r.ana, "openlibrary:OL900077W", mediafiles.BookEbook)
	if err != nil || res1.Ask.Ref != "openlibrary:OL900077W" || res1.Joined {
		t.Fatalf("first OL ask: %+v err=%v", res1, err)
	}
	// Second member joins the open ask (must not hit UNIQUE constraint / 500).
	res2, err := r.svc.AskBook(ctx, r.bo, "openlibrary:OL900077W", mediafiles.BookEbook)
	if err != nil || !res2.Joined || res2.Ask.ID != res1.Ask.ID {
		t.Fatalf("second OL ask join: %+v err=%v", res2, err)
	}
	// OpenBookAsks surfaces the open Open Library ask to both members.
	asks, err := OpenBookAsks(ctx, r.st.Read(), "OL900077W", r.ana.UserID)
	if err != nil || asks[mediafiles.BookEbook] == nil || !asks[mediafiles.BookEbook].Mine || asks[mediafiles.BookEbook].People != 2 {
		t.Fatalf("OpenBookAsks for OL: %+v err=%v", asks, err)
	}

	// Add the book to Library and verify AskBook returns InLibraryError.
	tid, _, err := r.svc.Library.AddBook(ctx, "openlibrary:OL900077W", library.BookAddOptions{
		Forms: []library.BookForm{{Format: mediafiles.BookEbook}},
	}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var inLib *InLibraryError
	if _, err := r.svc.AskBook(ctx, r.ana, "openlibrary:OL900077W", mediafiles.BookEbook); !errors.As(err, &inLib) || inLib.TitleID != tid {
		t.Fatalf("expected InLibraryError, got %v", err)
	}

	// Author follow by openlibrary:OL900001A matches numeric author row id and TellBookGateOpened.
	if _, err := r.svc.FollowBookSet(ctx, r.ana, "author", "openlibrary:OL900001A", BookSetFollowInput{}); err != nil {
		t.Fatal(err)
	}
	state, err := r.svc.BookSetFollowState(ctx, r.ana.UserID, "author", "1")
	if err != nil || !state.Following {
		t.Fatalf("numeric row follow state mismatch for OL author: %+v err=%v", state, err)
	}
	r.svc.TellBookGateOpened(ctx, tid, mediafiles.BookEbook)
	var noticed int
	if err := r.st.Read().QueryRowContext(ctx, "SELECT count(*) FROM book_gate_notices WHERE user_id = ?", r.ana.UserID).Scan(&noticed); err != nil || noticed == 0 {
		t.Fatalf("expected release notification for OL author follower, count=%d err=%v", noticed, err)
	}
}
