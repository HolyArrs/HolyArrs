package requests

import (
	"context"
	"errors"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

func (h *AskHandlers) bookAskError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrBadBookFormat), errors.Is(err, library.ErrBadBookID), errors.Is(err, library.ErrNoBookForm):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
		return true
	case errors.Is(err, library.ErrBookNeverAdd):
		webserver.Fail(w, http.StatusConflict, err.Error())
		return true
	case errors.Is(err, library.ErrNoBookSource), errors.Is(err, library.ErrNoBookFolder):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
		return true
	}
	return false
}

func (h *AskHandlers) hideBooksWhere(where string) string {
	if startup.FeatureOn(startup.Books) {
		return where
	}
	return "(" + where + ") AND a.kind != 'book'"
}

func validAskKindFilter(k string) bool {
	return k == "movie" || k == "show" || k == "artist" || (k == "book" && startup.FeatureOn(startup.Books))
}

func keepHiddenBookSettings(prev, next *Settings) {
	if startup.FeatureOn(startup.Books) {
		return
	}
	next.BooksPerWeek = prev.BooksPerWeek
	next.BookLibraryFolderID = prev.BookLibraryFolderID
	next.EbookPickRulesID = prev.EbookPickRulesID
	next.AudiobookPickRulesID = prev.AudiobookPickRulesID
}

func (h *AskHandlers) fillAskLimitBooks(ctx context.Context, x *AskLimitView, l Limit) error {
	if !startup.FeatureOn(startup.Books) {
		return nil
	}
	var err error
	if x.Books, err = PersonBookLimit(ctx, h.Store.Read(), x.UserID); err != nil {
		return err
	}
	if l.Books != nil {
		x.Used[KindBooks] = l.Books.Used
	}
	return nil
}

func (h *AskHandlers) keepHiddenBookLimit(ctx context.Context, userID int64, l *PersonLimit) error {
	if startup.FeatureOn(startup.Books) {
		return nil
	}
	bk, err := PersonBookLimit(ctx, h.Store.Read(), userID)
	if err != nil {
		return err
	}
	l.Books = bk
	return nil
}
