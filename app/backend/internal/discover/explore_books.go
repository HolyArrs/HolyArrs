package discover

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
)

// BookSearchItem is one book in GET /api/v1/books/search or /api/v1/explore/books.
type BookSearchItem struct {
	ID           string                         `json:"id"`
	BookID       string                         `json:"book_id"`
	Title        string                         `json:"title"`
	Authors      []string                       `json:"authors"`
	Year         int                            `json:"year,omitempty"`
	Cover        string                         `json:"cover,omitempty"`
	TitleID      int64                          `json:"title_id,omitempty"`
	HasEbook     bool                           `json:"has_ebook,omitempty"`
	HasAudiobook bool                           `json:"has_audiobook,omitempty"`
	OwnedFormats []string                       `json:"owned_formats,omitempty"`
	Asks         map[string]*requests.AskBrief  `json:"asks,omitempty"`
}

// BookExploreRow is one shelf on Explore > Books.
type BookExploreRow struct {
	ID      string           `json:"id"`
	Subject string           `json:"subject,omitempty"`
	Title   string           `json:"title"`
	Reason  string           `json:"reason,omitempty"`
	Items   []BookSearchItem `json:"items"`
}

// searchBooks answers GET /api/v1/books/search?q=<words> for any signed-in
// user who can see Books (members and managers alike).
func (h *TitleHandlers) searchBooks(w http.ResponseWriter, r *http.Request) {
	v := h.KidMax(r)
	if v.Hides("book") {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len(q) > 200 {
		webserver.Fail(w, http.StatusBadRequest, "send ?q=<title, author or ISBN>")
		return
	}
	found, err := h.Library.LookupBooks(r.Context(), q)
	if errors.Is(err, metadata.ErrNotFound) {
		found, err = []library.BookFound{}, nil
	}
	if err != nil {
		h.failBook(w, err)
		return
	}
	me := viewer(r.Context())
	out := make([]BookSearchItem, 0, len(found))
	for _, b := range found {
		if v.Max != "" && b.Adult {
			continue
		}
		out = append(out, h.bookSearchItem(r.Context(), b, me))
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"books": out})
}

func (h *TitleHandlers) bookSearchItem(ctx context.Context, b library.BookFound, me int64) BookSearchItem {
	_, bid := mediafiles.SplitBookRef(b.ID)
	item := BookSearchItem{
		ID:           b.ID,
		BookID:       bid,
		Title:        b.Name,
		Authors:      b.Authors,
		Year:         b.Year,
		Cover:        b.Poster,
		TitleID:      b.TitleID,
		HasEbook:     b.HasEbook,
		HasAudiobook: b.HasAudiobook,
	}
	if item.Authors == nil {
		item.Authors = []string{}
	}
	if b.TitleID > 0 {
		if owned, err := mediafiles.BookOwnedFormats(ctx, h.Store.Read(), b.TitleID); err == nil {
			item.OwnedFormats = owned
		}
	}
	if asks, err := requests.OpenBookAsks(ctx, h.Store.Read(), bid, me); err == nil && len(asks) > 0 {
		item.Asks = asks
	}
	return item
}

// exploreBooks answers GET /api/v1/explore/books with curated shelves from the
// Library's authors, book series and the book metadata catalog.
func (h *TitleHandlers) exploreBooks(w http.ResponseWriter, r *http.Request) {
	v := h.KidMax(r)
	if v.Hides("book") {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	ctx := r.Context()
	me := viewer(ctx)
	rows := []BookExploreRow{}
	seenBookIDs := map[string]bool{}

	// 1. Books already in the Library (newest first, up to 20).
	libTitles, err := mediafiles.RecentBookTitles(ctx, h.Store.Read(), 20)
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	var libItems []BookSearchItem
	var authorSetIDs, seriesSetIDs []string
	for _, t := range libTitles {
		if !v.Allows(t.Kind, t.Rating) {
			continue
		}
		src, bid := mediafiles.TitleBookRef(t)
		if bid != "" {
			seenBookIDs[bid] = true
		}
		tv, err := h.TitleView(ctx, t)
		if err != nil {
			continue
		}
		var authors []string
		if tv.Book != nil {
			for _, a := range tv.Book.Authors {
				authors = append(authors, a.Name)
				if len(authorSetIDs) < 3 && a.ID > 0 {
					authorSetIDs = append(authorSetIDs, strconv.FormatInt(a.ID, 10))
				}
			}
			if tv.Book.Set != nil && tv.Book.Set.ID > 0 && len(seriesSetIDs) < 3 {
				sID := strconv.FormatInt(tv.Book.Set.ID, 10)
				if !slices.Contains(seriesSetIDs, sID) {
					seriesSetIDs = append(seriesSetIDs, sID)
				}
			}
		}
		ownedForms, _ := mediafiles.BookOwnedFormats(ctx, h.Store.Read(), t.ID)
		cover := ""
		if len(tv.Artwork) > 0 {
			cover = tv.Artwork[0]
		}
		year := 0
		if t.Year != nil {
			year = *t.Year
		}
		it := BookSearchItem{
			ID:           mediafiles.BookQualifiedID(src, bid),
			BookID:       bid,
			Title:        t.Name,
			Authors:      authors,
			Year:         year,
			Cover:        cover,
			TitleID:      t.ID,
			OwnedFormats: ownedForms,
		}
		if it.Authors == nil {
			it.Authors = []string{}
		}
		if bid != "" {
			if asks, err := requests.OpenBookAsks(ctx, h.Store.Read(), bid, me); err == nil && len(asks) > 0 {
				it.Asks = asks
			}
		}
		libItems = append(libItems, it)
	}

	// 2. More books in book series represented in the Library.
	for _, sid := range seriesSetIDs {
		set, err := h.Library.BookSetOf(ctx, true, sid, ArtworkLinks)
		if err != nil {
			continue
		}
		var items []BookSearchItem
		for _, g := range set.Groups {
			for _, b := range g.Books {
				if b.TitleID > 0 || (v.Max != "" && b.Adult) {
					continue
				}
				_, bid := mediafiles.SplitBookRef(b.ID)
				if bid == "" || seenBookIDs[bid] {
					continue
				}
				seenBookIDs[bid] = true
				it := BookSearchItem{
					ID:           b.ID,
					BookID:       bid,
					Title:        b.Name,
					Authors:      []string{},
					Year:         b.Year,
					Cover:        b.Poster,
					HasEbook:     slices.Contains(b.Forms, mediafiles.BookEbook),
					HasAudiobook: slices.Contains(b.Forms, mediafiles.BookAudiobook),
				}
				if asks, err := requests.OpenBookAsks(ctx, h.Store.Read(), bid, me); err == nil && len(asks) > 0 {
					it.Asks = asks
				}
				items = append(items, it)
			}
		}
		if len(items) > 0 {
			rows = append(rows, BookExploreRow{
				ID:      "bookset:" + sid,
				Subject: set.Name,
				Title:   "More in " + set.Name,
				Reason:  "Books not yet in your Library",
				Items:   items,
			})
		}
	}

	// 3. More books by authors in the Library.
	for _, aid := range authorSetIDs {
		set, err := h.Library.BookSetOf(ctx, false, aid, ArtworkLinks)
		if err != nil {
			continue
		}
		var items []BookSearchItem
		for _, g := range set.Groups {
			for _, b := range g.Books {
				if b.TitleID > 0 || (v.Max != "" && b.Adult) {
					continue
				}
				_, bid := mediafiles.SplitBookRef(b.ID)
				if bid == "" || seenBookIDs[bid] {
					continue
				}
				seenBookIDs[bid] = true
				it := BookSearchItem{
					ID:           b.ID,
					BookID:       bid,
					Title:        b.Name,
					Authors:      []string{set.Name},
					Year:         b.Year,
					Cover:        b.Poster,
					HasEbook:     slices.Contains(b.Forms, mediafiles.BookEbook),
					HasAudiobook: slices.Contains(b.Forms, mediafiles.BookAudiobook),
				}
				if asks, err := requests.OpenBookAsks(ctx, h.Store.Read(), bid, me); err == nil && len(asks) > 0 {
					it.Asks = asks
				}
				items = append(items, it)
			}
		}
		if len(items) > 0 {
			rows = append(rows, BookExploreRow{
				ID:      "author:" + aid,
				Subject: set.Name,
				Title:   "More by " + set.Name,
				Reason:  "From an author in your Library",
				Items:   items,
			})
		}
	}

	// 4. Discovery shelf from book metadata search (works even on an empty Library).
	if h.Library != nil && h.Library.Books != nil {
		if found, err := h.Library.LookupBooks(ctx, "the"); err == nil && len(found) > 0 {
			var items []BookSearchItem
			for _, b := range found {
				if v.Max != "" && b.Adult {
					continue
				}
				items = append(items, h.bookSearchItem(ctx, b, me))
			}
			if len(items) > 0 {
				rows = append(rows, BookExploreRow{
					ID:     "explore:books",
					Title:  "Books to explore",
					Reason: "Featured books and audiobooks",
					Items:  items,
				})
			}
		}
	}

	// 5. Library books shelf (kept after discovery/recommendations when present).
	if len(libItems) > 0 {
		rows = append(rows, BookExploreRow{
			ID:     "library:books",
			Title:  "In your Library",
			Reason: "Books already in your Library",
			Items:  libItems,
		})
	}

	resp := map[string]any{"rows": rows}
	if h.Library != nil && h.Library.Books != nil {
		if k, ok := h.Library.Books.(interface{ SourceKind() string }); ok && k.SourceKind() == metadata.OpenLibrarySource {
			resp["source"] = metadata.OpenLibrarySource
			resp["note"] = "openlibrary_explore"
		}
	}
	webserver.WriteJSON(w, http.StatusOK, resp)
}
