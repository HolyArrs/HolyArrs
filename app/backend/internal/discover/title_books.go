package discover

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// bookInfo is a book's BookInfo, from the facts of a list when ctx has them.
func bookInfo(ctx context.Context, db database.Lister, titleID int64, versions []mediafiles.Version) (*mediafiles.BookInfo, error) {
	var books map[int64]*mediafiles.BookInfo
	if facts := factsOf(ctx); facts != nil {
		books = facts.books
	} else {
		var err error
		if books, err = mediafiles.BooksOf(ctx, db, mediafiles.SelectTitleIDList([]int64{titleID}), map[int64][]mediafiles.Version{titleID: versions}); err != nil {
			return nil, err
		}
	}
	if b := books[titleID]; b != nil {
		return b, nil
	}
	return &mediafiles.BookInfo{Authors: []mediafiles.BookPerson{}, Narrators: []string{}}, nil
}
