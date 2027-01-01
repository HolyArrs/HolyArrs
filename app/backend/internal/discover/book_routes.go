package discover

import (
	"errors"
	"net/http"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// addBook adds a book with the forms wanted of it. The route is of the books
// part, so while the books switch is off it answers like one that is not there.
func (h *TitleHandlers) addBook(w http.ResponseWriter, r *http.Request) {
	const help = `send {"id": "holyarrs:<id>", "forms": [{"format": "ebook"}, {"format": "audiobook"}]} with optional library_folder_id, keep_up_to_date, release_gate, gate_delay_days, tags; a form also takes edition_id, label, library_folder_id, keep_up_to_date`
	var body struct {
		ID string `json:"id"`
		library.BookAddOptions
	}
	if !webserver.Decode(w, r, &body, help) {
		return
	}
	id, jobID, err := h.Library.AddBook(r.Context(), body.ID, body.BookAddOptions, h.Actor(r))
	if errors.Is(err, metadata.ErrNotFound) {
		webserver.Fail(w, http.StatusNotFound, "no book with that id")
		return
	}
	if err != nil {
		h.failBook(w, err)
		return
	}
	var t mediafiles.Title
	if err := database.Get(r.Context(), h.Store.Read(), "titles", id, &t); err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	v, err := h.TitleView(r.Context(), t)
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	if h.Live {
		h.PublishTitleView(v)
	}
	webserver.WriteJSON(w, http.StatusCreated, map[string]any{"title": v, "job_id": jobID})
}

// failBook answers a refusal about books. A book nobody asked for yet takes the
// metadata server a moment.
func (h *TitleHandlers) failBook(w http.ResponseWriter, err error) {
	if errors.Is(err, metadata.ErrServicePending) {
		webserver.Fail(w, http.StatusServiceUnavailable, "the metadata server is still fetching this; try again in a minute")
		return
	}
	h.Fail(w, err)
}

// lookupBooks finds books to add, bring in or match by title and author, or
// one by its id, which also lists its editions.
func (h *TitleHandlers) lookupBooks(w http.ResponseWriter, r *http.Request) {
	v := h.KidMax(r)
	if v.Hides("book") {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	term := strings.TrimSpace(r.URL.Query().Get("term"))
	if term == "" || len(term) > 200 {
		webserver.Fail(w, http.StatusBadRequest, "send ?term=<title and author>, an ISBN, or an id such as holyarrs:<id>")
		return
	}
	found, err := h.Library.LookupBooks(r.Context(), term)
	if errors.Is(err, metadata.ErrNotFound) {
		found, err = []library.BookFound{}, nil
	}
	if err != nil {
		h.Fail(w, err)
		return
	}
	if v.Max != "" {
		kept := []library.BookFound{}
		for _, b := range found {
			if !b.Adult {
				kept = append(kept, b)
			}
		}
		found = kept
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"books": found})
}
