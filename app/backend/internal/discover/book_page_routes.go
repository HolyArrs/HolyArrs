package discover

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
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
	out := struct {
		library.BookPage
		Asks map[string]*requests.AskBrief `json:"asks,omitempty"`
	}{BookPage: page}
	if _, bid := mediafiles.TitleBookRef(t); bid != "" {
		if asks, err := requests.OpenBookAsks(r.Context(), h.Store.Read(), bid, viewer(r.Context())); err == nil {
			out.Asks = asks
		}
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}

// getBookDetails returns metadata details for a book (in or outside the
// Library) together with any owned formats and open book requests for the
// viewer. Used by /title/book/<id> so members can view, request and follow
// books not yet in the Library.
func (h *TitleHandlers) getBookDetails(w http.ResponseWriter, r *http.Request) {
	v := h.KidMax(r)
	if v.Hides("book") {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	raw := strings.TrimSpace(r.PathValue("id"))
	site, id := mediafiles.SplitBookRef(raw)
	valid := (site == mediafiles.BookIDKey && metadata.ValidBookID(id)) ||
		(site == mediafiles.BookOpenLibraryKey && metadata.IsOpenLibraryWorkID(id))
	if !valid {
		webserver.Fail(w, http.StatusBadRequest, "invalid book id")
		return
	}
	b, err := h.Library.LookupBook(r.Context(), site+":"+id)
	if errors.Is(err, metadata.ErrNotFound) {
		webserver.Fail(w, http.StatusNotFound, "no book with that id")
		return
	}
	if err != nil {
		h.failBook(w, err)
		return
	}
	if !v.Allows("book", metadata.BookAgeRating(b.Adult)) {
		webserver.Fail(w, http.StatusForbidden, "This account cannot open adult books.")
		return
	}
	db := h.Store.Read()
	sites := map[string]string{}
	for k, val := range b.IDs {
		sites[k] = val
	}
	var serverIDs []string
	src := metadata.BookSourceKind(b.Source)
	if src == metadata.OpenLibrarySource {
		sites[mediafiles.BookOpenLibraryKey] = b.ID
	} else {
		serverIDs = append([]string{b.ID}, b.MergedFrom...)
	}
	tid, err := mediafiles.BookByIDs(r.Context(), db, 0, serverIDs, sites)
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	if tid == 0 {
		var isbns []string
		for _, ed := range b.Editions {
			isbns = append(isbns, ed.ISBNs...)
		}
		if tid, err = mediafiles.BookByISBNs(r.Context(), db, 0, isbns); err != nil {
			webserver.Internal(w, "api", err)
			return
		}
	}
	ownedForms := []string{}
	if tid != 0 {
		if got, err := mediafiles.BookOwnedFormats(r.Context(), db, tid); err == nil {
			ownedForms = got
		}
	}
	asks, _ := requests.OpenBookAsks(r.Context(), db, b.ID, viewer(r.Context()))
	cover := ""
	if h.Library.Books != nil {
		cover = library.CoverLink(h.Library.Books.Cover(b))
	}
	type authorRef struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	authors := make([]authorRef, 0, len(b.Authors))
	for _, a := range b.Authors {
		authors = append(authors, authorRef{ID: mediafiles.BookQualifiedID(src, a.ID), Name: a.Name})
	}
	type seriesRef struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Position string `json:"position,omitempty"`
		Main     bool   `json:"main,omitempty"`
	}
	series := make([]seriesRef, 0, len(b.Series))
	for _, s := range b.Series {
		series = append(series, seriesRef{ID: mediafiles.BookQualifiedID(src, s.ID), Name: s.Name, Position: s.Position, Main: s.Main})
	}
	hasEbook, hasAudio, audioMS := false, false, 0
	var narrators []string
	for _, e := range b.Editions {
		switch e.Format {
		case metadata.BookEbook:
			hasEbook = true
		case metadata.BookAudiobook:
			hasAudio = true
			if audioMS == 0 || e.ID == b.PreferredAudiobook {
				if e.LengthMS > 0 {
					audioMS = e.LengthMS
				}
				if len(e.Narrators) > 0 {
					narrators = e.Narrators
				}
			}
		}
	}
	out := map[string]any{
		"id":            mediafiles.BookQualifiedID(src, b.ID),
		"book_id":       b.ID,
		"source":        src,
		"title":         b.Title,
		"subtitle":      b.Subtitle,
		"overview":      b.Overview,
		"language":      b.Language,
		"published":     b.FirstPublished,
		"authors":       authors,
		"series":        series,
		"genres":        b.Genres,
		"cover":         cover,
		"has_ebook":     hasEbook,
		"has_audiobook": hasAudio,
		"length_ms":     audioMS,
		"narrators":     narrators,
		"owned_formats": ownedForms,
	}
	if tid != 0 {
		out["title_id"] = tid
	}
	if len(asks) > 0 {
		out["asks"] = asks
	}
	webserver.WriteJSON(w, http.StatusOK, out)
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
