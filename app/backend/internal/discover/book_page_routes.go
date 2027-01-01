package discover

import (
	"errors"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// book reads the {id} Title and answers 404 when it is no book.
func (h *TitleHandlers) book(w http.ResponseWriter, r *http.Request) (mediafiles.Title, bool) {
	t, ok := h.TitleID(w, r)
	if ok && t.Kind != "book" {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return t, false
	}
	return t, ok
}

// getBookPage is a book's copies with their files in order, and its editions.
func (h *TitleHandlers) getBookPage(w http.ResponseWriter, r *http.Request) {
	t, ok := h.book(w, r)
	if !ok {
		return
	}
	page, err := library.BookPageOf(r.Context(), h.Store.Read(), t.ID, SeesLibraryDetail(r.Context()))
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, page)
}

// getBookShelves is the other books of a book's series and first author.
func (h *TitleHandlers) getBookShelves(w http.ResponseWriter, r *http.Request) {
	t, ok := h.book(w, r)
	if !ok {
		return
	}
	shelves, err := h.Library.ShelvesOfBook(r.Context(), t.ID, ArtworkLinks)
	if err != nil {
		h.Fail(w, err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, shelves)
}

// getBookAuthor is an author's page, getBookSeries that of a series: the books
// the metadata server lists with what of them is in the Library.
func (h *TitleHandlers) getBookAuthor(w http.ResponseWriter, r *http.Request) { h.bookSet(w, r, false) }

func (h *TitleHandlers) getBookSeries(w http.ResponseWriter, r *http.Request) { h.bookSet(w, r, true) }

func (h *TitleHandlers) bookSet(w http.ResponseWriter, r *http.Request, series bool) {
	// Books have no age rating, so a person with an age limit sees none.
	if !h.KidMax(r).Allows("book", "") {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	set, err := h.Library.BookSetOf(r.Context(), series, r.PathValue("id"), ArtworkLinks)
	if errors.Is(err, metadata.ErrNotFound) {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		h.failBook(w, err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, set)
}
