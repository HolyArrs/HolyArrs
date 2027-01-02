package requests

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// FollowHandlers are the follow routes: titles in the Library, and shows
// and movies by TMDB id before they land.
type FollowHandlers struct {
	Svc    *Service
	Person func(r *http.Request) Person
	// Title reads the {id} title of the path, answering 404 itself.
	Title func(w http.ResponseWriter, r *http.Request) (mediafiles.Title, bool)
	// Changed runs after a person's Library follows change.
	Changed func(userID int64)
	// Metadata, when set, gives followed Library titles' names in the page's language.
	Metadata metadata.Provider
}

// Routes registers the follow routes.
func (h *FollowHandlers) Routes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/my/follows", h.myFollows)
	m.HandleFunc("GET /api/v1/titles/{id}/follow", h.getFollow)
	m.HandleFunc("PUT /api/v1/titles/{id}/follow", h.putFollow)
	m.HandleFunc("DELETE /api/v1/titles/{id}/follow", h.deleteFollow)
	m.HandleFunc("GET /api/v1/metadata/show/{tmdb_id}/follow", h.getShowFollow)
	m.HandleFunc("PUT /api/v1/metadata/show/{tmdb_id}/follow", h.putShowFollow)
	m.HandleFunc("DELETE /api/v1/metadata/show/{tmdb_id}/follow", h.deleteShowFollow)
	m.HandleFunc("GET /api/v1/metadata/movie/{tmdb_id}/follow", h.getMovieFollow)
	m.HandleFunc("PUT /api/v1/metadata/movie/{tmdb_id}/follow", h.putMovieFollow)
	m.HandleFunc("DELETE /api/v1/metadata/movie/{tmdb_id}/follow", h.deleteMovieFollow)
	m.HandleFunc("GET /api/v1/books/details/{id}/follow", h.getBookFollow)
	m.HandleFunc("PUT /api/v1/books/details/{id}/follow", h.putBookFollow)
	m.HandleFunc("DELETE /api/v1/books/details/{id}/follow", h.deleteBookFollow)
	m.HandleFunc("GET /api/v1/books/authors/{id}/follow", h.getBookAuthorFollow)
	m.HandleFunc("PUT /api/v1/books/authors/{id}/follow", h.putBookAuthorFollow)
	m.HandleFunc("DELETE /api/v1/books/authors/{id}/follow", h.deleteBookAuthorFollow)
	m.HandleFunc("GET /api/v1/books/series/{id}/follow", h.getBookSeriesFollow)
	m.HandleFunc("PUT /api/v1/books/series/{id}/follow", h.putBookSeriesFollow)
	m.HandleFunc("DELETE /api/v1/books/series/{id}/follow", h.deleteBookSeriesFollow)
}

// Follow a movie by TMDB id: one in the Library is followed as its title;
// one not in the Library (often not out yet) waits, the person hears once
// when it lands, and the follow moves onto the Library title.

func (h *FollowHandlers) movieFollowState(w http.ResponseWriter, r *http.Request, tmdbID string) {
	on, err := h.Svc.IsFollowingMovieTMDB(r.Context(), h.Person(r).UserID, tmdbID)
	if errors.Is(err, ErrBadTMDBID) {
		webserver.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		webserver.Internal(w, "requests", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"tmdb_id": tmdbID, "following": on})
}

func (h *FollowHandlers) getMovieFollow(w http.ResponseWriter, r *http.Request) {
	h.movieFollowState(w, r, r.PathValue("tmdb_id"))
}

func (h *FollowHandlers) putMovieFollow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("tmdb_id")
	switch err := h.Svc.FollowMovieTMDB(r.Context(), h.Person(r), id); {
	case errors.Is(err, ErrBadTMDBID):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFollowable):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrAboveLimit):
		webserver.Fail(w, http.StatusForbidden, err.Error())
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.movieFollowState(w, r, id)
	}
}

func (h *FollowHandlers) deleteMovieFollow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("tmdb_id")
	switch err := h.Svc.UnfollowMovieTMDB(r.Context(), h.Person(r).UserID, id); {
	case errors.Is(err, ErrBadTMDBID):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.movieFollowState(w, r, id)
	}
}

// Follow by TMDB id: a show not in the Library yet can be followed; the
// person hears when it lands and, from then on, about its new seasons.

func (h *FollowHandlers) showFollowState(w http.ResponseWriter, r *http.Request, tmdbID string, titleID int64) {
	on, err := h.Svc.IsFollowingShowTMDB(r.Context(), h.Person(r).UserID, tmdbID)
	if errors.Is(err, ErrBadTMDBID) {
		webserver.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		webserver.Internal(w, "requests", err)
		return
	}
	out := map[string]any{"tmdb_id": tmdbID, "following": on}
	if titleID != 0 {
		out["title_id"] = titleID
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}

func (h *FollowHandlers) getShowFollow(w http.ResponseWriter, r *http.Request) {
	h.showFollowState(w, r, r.PathValue("tmdb_id"), 0)
}

func (h *FollowHandlers) putShowFollow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("tmdb_id")
	tid, err := h.Svc.FollowShowTMDB(r.Context(), h.Person(r), id)
	switch {
	case errors.Is(err, ErrBadTMDBID), errors.Is(err, ErrNotFollowable):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrAboveLimit):
		webserver.Fail(w, http.StatusForbidden, err.Error())
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.showFollowState(w, r, id, tid)
	}
}

func (h *FollowHandlers) deleteShowFollow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("tmdb_id")
	err := h.Svc.UnfollowShowTMDB(r.Context(), h.Person(r).UserID, id)
	switch {
	case errors.Is(err, ErrBadTMDBID):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.showFollowState(w, r, id, 0)
	}
}

func (h *FollowHandlers) myFollows(w http.ResponseWriter, r *http.Request) {
	p := h.Person(r)
	fs, err := h.Svc.Following(r.Context(), p.UserID)
	if err != nil {
		webserver.Internal(w, "requests", err)
		return
	}
	if (metadata.View{Hidden: p.Hidden}).Hides("book") {
		kept := fs[:0]
		for _, f := range fs {
			if f.Kind != "book" && f.Kind != "book_author" && f.Kind != "book_series" {
				kept = append(kept, f)
			}
		}
		fs = kept
	}
	var ids []int64
	for _, f := range fs {
		if f.TitleID > 0 {
			ids = append(ids, f.TitleID)
		}
	}
	names := mediafiles.LocalNames(r, h.Metadata, h.Svc.Store.Read(), ids)
	for i := range fs {
		fs[i].Name = cmp.Or(names[fs[i].TitleID], fs[i].Name)
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"follows": fs})
}

func (h *FollowHandlers) followState(w http.ResponseWriter, r *http.Request, titleID int64) {
	on, err := h.Svc.IsFollowing(r.Context(), h.Person(r).UserID, titleID)
	if err != nil {
		webserver.Internal(w, "requests", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"title_id": titleID, "following": on})
}

func (h *FollowHandlers) getFollow(w http.ResponseWriter, r *http.Request) {
	if t, ok := h.Title(w, r); ok {
		h.followState(w, r, t.ID)
	}
}

func (h *FollowHandlers) putFollow(w http.ResponseWriter, r *http.Request) {
	t, ok := h.Title(w, r)
	if !ok {
		return
	}
	switch err := h.Svc.FollowTitle(r.Context(), h.Person(r), t.ID); {
	case errors.Is(err, ErrNotFollowable):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrAboveLimit):
		webserver.Fail(w, http.StatusForbidden, err.Error())
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.Changed(h.Person(r).UserID)
		h.followState(w, r, t.ID)
	}
}

func (h *FollowHandlers) deleteFollow(w http.ResponseWriter, r *http.Request) {
	t, ok := h.Title(w, r)
	if !ok {
		return
	}
	if err := h.Svc.Unfollow(r.Context(), h.Person(r).UserID, t.ID); err != nil {
		webserver.Internal(w, "requests", err)
		return
	}
	h.Changed(h.Person(r).UserID)
	h.followState(w, r, t.ID)
}

func (h *FollowHandlers) bookFollowState(w http.ResponseWriter, r *http.Request, id string, titleID int64) {
	on, err := h.Svc.IsFollowingBookID(r.Context(), h.Person(r).UserID, id)
	if errors.Is(err, ErrNotFollowable) {
		webserver.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		webserver.Internal(w, "requests", err)
		return
	}
	out := map[string]any{"book_id": cleanBookID(id), "following": on}
	if titleID != 0 {
		out["title_id"] = titleID
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}

func (h *FollowHandlers) getBookFollow(w http.ResponseWriter, r *http.Request) {
	p := h.Person(r)
	if partHidden(p, "book") != nil || !h.Svc.BookAllowedFor(r.Context(), p, r.PathValue("id")) {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	h.bookFollowState(w, r, r.PathValue("id"), 0)
}

func (h *FollowHandlers) putBookFollow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tid, err := h.Svc.FollowBookID(r.Context(), h.Person(r), id)
	switch {
	case errors.Is(err, ErrNotFollowable):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrAboveLimit):
		webserver.Fail(w, http.StatusForbidden, err.Error())
	case errors.Is(err, metadata.ErrNotFound):
		webserver.Fail(w, http.StatusNotFound, "book not found")
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.Changed(h.Person(r).UserID)
		h.bookFollowState(w, r, id, tid)
	}
}

func (h *FollowHandlers) deleteBookFollow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	switch err := h.Svc.UnfollowBookID(r.Context(), h.Person(r).UserID, id); {
	case errors.Is(err, ErrNotFollowable):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.Changed(h.Person(r).UserID)
		h.bookFollowState(w, r, id, 0)
	}
}

func (h *FollowHandlers) getBookAuthorFollow(w http.ResponseWriter, r *http.Request) {
	h.getBookSetFollow(w, r, "author")
}
func (h *FollowHandlers) putBookAuthorFollow(w http.ResponseWriter, r *http.Request) {
	h.putBookSetFollow(w, r, "author")
}
func (h *FollowHandlers) deleteBookAuthorFollow(w http.ResponseWriter, r *http.Request) {
	h.deleteBookSetFollow(w, r, "author")
}
func (h *FollowHandlers) getBookSeriesFollow(w http.ResponseWriter, r *http.Request) {
	h.getBookSetFollow(w, r, "series")
}
func (h *FollowHandlers) putBookSeriesFollow(w http.ResponseWriter, r *http.Request) {
	h.putBookSetFollow(w, r, "series")
}
func (h *FollowHandlers) deleteBookSeriesFollow(w http.ResponseWriter, r *http.Request) {
	h.deleteBookSetFollow(w, r, "series")
}

func (h *FollowHandlers) getBookSetFollow(w http.ResponseWriter, r *http.Request, kind string) {
	if partHidden(h.Person(r), "book") != nil {
		webserver.Fail(w, http.StatusNotFound, "not found")
		return
	}
	got, err := h.Svc.BookSetFollowState(r.Context(), h.Person(r).UserID, kind, r.PathValue("id"))
	if errors.Is(err, ErrBadBookSetFollow) {
		webserver.Fail(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		webserver.Internal(w, "requests", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, got)
}

func (h *FollowHandlers) putBookSetFollow(w http.ResponseWriter, r *http.Request, kind string) {
	var in BookSetFollowInput
	if r.Body != nil {
		err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
		if err != nil && !errors.Is(err, io.EOF) {
			webserver.Fail(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	got, err := h.Svc.FollowBookSet(r.Context(), h.Person(r), kind, r.PathValue("id"), in)
	switch {
	case errors.Is(err, ErrBadBookSetFollow):
		webserver.Fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrNotFollowable):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrAboveLimit):
		webserver.Fail(w, http.StatusForbidden, err.Error())
	case err != nil:
		webserver.Internal(w, "requests", err)
	default:
		h.Changed(h.Person(r).UserID)
		webserver.WriteJSON(w, http.StatusOK, got)
	}
}

func (h *FollowHandlers) deleteBookSetFollow(w http.ResponseWriter, r *http.Request, kind string) {
	id := r.PathValue("id")
	if err := h.Svc.UnfollowBookSet(r.Context(), h.Person(r).UserID, kind, id); err != nil {
		if errors.Is(err, ErrBadBookSetFollow) {
			webserver.Fail(w, http.StatusNotFound, err.Error())
			return
		}
		webserver.Internal(w, "requests", err)
		return
	}
	h.Changed(h.Person(r).UserID)
	h.getBookSetFollow(w, r, kind)
}
