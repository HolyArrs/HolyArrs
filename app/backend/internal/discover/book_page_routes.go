package discover

import (
	"context"
	"errors"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// book reads the {id} Title and answers 404 when it is no book or hidden from the viewer.
func (h *TitleHandlers) book(w http.ResponseWriter, r *http.Request) (mediafiles.Title, bool) {
	t, ok := h.TitleID(w, r)
	if ok && (t.Kind != "book" || !h.KidMax(r).Allows(t.Kind, t.Rating)) {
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
	if v := h.KidMax(r); v.Max != "" {
		if err := h.filterKidBookShelves(r.Context(), v, &shelves); err != nil {
			webserver.Internal(w, "api", err)
			return
		}
	}
	webserver.WriteJSON(w, http.StatusOK, shelves)
}

// getBookAuthor is an author's page, getBookSeries that of a series: the books
// the metadata server lists with what of them is in the Library.
func (h *TitleHandlers) getBookAuthor(w http.ResponseWriter, r *http.Request) { h.bookSet(w, r, false) }

func (h *TitleHandlers) getBookSeries(w http.ResponseWriter, r *http.Request) { h.bookSet(w, r, true) }

func (h *TitleHandlers) bookSet(w http.ResponseWriter, r *http.Request, series bool) {
	v := h.KidMax(r)
	if !v.Allows("book", "") {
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
	if v.Max != "" {
		if err := h.filterKidBookSet(r.Context(), v, &set); err != nil {
			webserver.Internal(w, "api", err)
			return
		}
	}
	webserver.WriteJSON(w, http.StatusOK, set)
}

func (h *TitleHandlers) filterKidBookShelves(ctx context.Context, v metadata.View, s *library.BookShelves) error {
	var ids []int64
	for _, sh := range []*library.BookShelf{s.Set, s.Author} {
		if sh == nil {
			continue
		}
		for _, b := range sh.Books {
			if b.TitleID > 0 {
				ids = append(ids, b.TitleID)
			}
		}
	}
	allowed, err := mediafiles.AllowedTitles(ctx, h.Store.Read(), v, ids)
	if err != nil {
		return err
	}
	filter := func(sh *library.BookShelf) *library.BookShelf {
		if sh == nil {
			return nil
		}
		kept := []library.ShelfBook{}
		for _, b := range sh.Books {
			if b.Adult || (b.TitleID > 0 && !allowed[b.TitleID]) {
				continue
			}
			kept = append(kept, b)
		}
		if len(kept) == 0 {
			return nil
		}
		sh.Books = kept
		return sh
	}
	s.Set = filter(s.Set)
	s.Author = filter(s.Author)
	return nil
}

func (h *TitleHandlers) filterKidBookSet(ctx context.Context, v metadata.View, set *library.BookSet) error {
	var ids []int64
	for _, g := range set.Groups {
		for _, b := range g.Books {
			if b.TitleID > 0 {
				ids = append(ids, b.TitleID)
			}
		}
	}
	allowed, err := mediafiles.AllowedTitles(ctx, h.Store.Read(), v, ids)
	if err != nil {
		return err
	}
	keptGroups := []library.BookSetGroup{}
	for _, g := range set.Groups {
		kept := []library.BookSetBook{}
		for _, b := range g.Books {
			if b.Adult || (b.TitleID > 0 && !allowed[b.TitleID]) {
				continue
			}
			kept = append(kept, b)
		}
		if len(kept) > 0 {
			g.Books = kept
			keptGroups = append(keptGroups, g)
		}
	}
	set.Groups = keptGroups
	return nil
}
