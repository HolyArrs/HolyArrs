package games

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// Handlers serves the Games routes.
type Handlers struct {
	Service *Service
}

// Routes registers every route of this module.
func (h *Handlers) Routes(m *webserver.Router) {
	m.Handle("GET /api/v1/games", webserver.PermManageLibrary, http.HandlerFunc(h.list))
	m.Handle("POST /api/v1/games", webserver.PermManageLibrary, http.HandlerFunc(h.add))
	m.Handle("GET /api/v1/games/lookup", webserver.PermManageLibrary, http.HandlerFunc(h.lookup))
	m.Handle("GET /api/v1/games/platforms", webserver.PermManageLibrary, http.HandlerFunc(h.platforms))
	m.Handle("GET /api/v1/games/{id}", webserver.PermManageLibrary, http.HandlerFunc(h.view))
	m.Handle("PUT /api/v1/games/{id}", webserver.PermManageLibrary, http.HandlerFunc(h.edit))
	m.Handle("DELETE /api/v1/games/{id}", webserver.PermManageLibrary, http.HandlerFunc(h.remove))
	m.Handle("POST /api/v1/games/{id}/search", webserver.PermManageLibrary, http.HandlerFunc(h.search))
	m.Handle("POST /api/v1/games/{id}/refresh", webserver.PermManageLibrary, http.HandlerFunc(h.refresh))
	m.Handle("POST /api/v1/games/{id}/look-again", webserver.PermManageLibrary, http.HandlerFunc(h.lookAgain))
	m.Handle("POST /api/v1/games/releases/{id}/pick", webserver.PermManageLibrary, http.HandlerFunc(h.pick))
	m.Handle("POST /api/v1/games/releases/{id}/turn-down", webserver.PermManageLibrary, http.HandlerFunc(h.turnDown))
	m.Handle("GET /api/v1/settings/games", webserver.PermManageLibrary, http.HandlerFunc(h.getSettings))
	m.Handle("PUT /api/v1/settings/games", webserver.PermSettings, http.HandlerFunc(h.putSettings))
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		webserver.Fail(w, http.StatusBadRequest, "bad id")
		return 0, false
	}
	return id, true
}

// fail answers an error with the status it calls for.
func fail(w http.ResponseWriter, who string, err error) {
	var nd *downloads.NoDownloaderError
	switch {
	case errors.Is(err, ErrNotFound):
		webserver.Fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, ErrKept), errors.Is(err, ErrBusy):
		webserver.Fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNoKeys), errors.Is(err, sources.ErrNoGameSources), errors.Is(err, sources.ErrNothingToSearch), errors.As(err, &nd),
		errors.Is(err, downloads.ErrLooseProtocol):
		webserver.Fail(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, errNotThere):
		webserver.Fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, database.ErrNotFound):
		webserver.Fail(w, http.StatusNotFound, "not found")
	default:
		// Lookups, Sources and Downloaders answer in words meant for people;
		// they never carry a key or an address with one.
		msg := err.Error()
		if strings.TrimSpace(msg) == "" {
			webserver.Internal(w, who, err)
			return
		}
		webserver.Fail(w, http.StatusBadGateway, msg)
	}
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	out, err := h.Service.List(r.Context())
	if err != nil {
		webserver.Internal(w, "games list", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) lookup(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len(q) > 200 {
		webserver.Fail(w, http.StatusBadRequest, "send q, the name to look for")
		return
	}
	out, err := h.Service.Find(r.Context(), q)
	if err != nil {
		fail(w, "games lookup", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) platforms(w http.ResponseWriter, r *http.Request) {
	webserver.WriteJSON(w, http.StatusOK, Platforms())
}

func (h *Handlers) add(w http.ResponseWriter, r *http.Request) {
	var in AddInput
	if !webserver.Decode(w, r, &in, "send source, source_id and platform") {
		return
	}
	if (in.Source != "igdb" && in.Source != "rawg") || in.SourceID == "" || len(in.SourceID) > 40 {
		webserver.Fail(w, http.StatusBadRequest, "send source (igdb or rawg) and source_id")
		return
	}
	g, err := h.Service.Add(r.Context(), in)
	if err != nil {
		fail(w, "games add", err)
		return
	}
	webserver.WriteJSON(w, http.StatusCreated, g)
}

func (h *Handlers) view(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := h.Service.View(r.Context(), id)
	if err != nil {
		fail(w, "games view", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, v)
}

func (h *Handlers) edit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		AutoSearch *bool `json:"auto_search"`
	}
	if !webserver.Decode(w, r, &in, "send auto_search") {
		return
	}
	if in.AutoSearch != nil {
		if err := h.Service.SetAutoSearch(r.Context(), id, *in.AutoSearch); err != nil {
			fail(w, "games edit", err)
			return
		}
	}
	h.view(w, r)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Service.Remove(r.Context(), id); err != nil {
		fail(w, "games remove", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) search(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Pick bool `json:"pick"`
	}
	if r.ContentLength != 0 && !webserver.Decode(w, r, &in, "send pick (true sends the best Release)") {
		return
	}
	out, err := h.Service.SearchGame(r.Context(), id, true, in.Pick)
	if err != nil {
		fail(w, "games search", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) refresh(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := h.Service.Refresh(r.Context(), id); err != nil {
		fail(w, "games refresh", err)
		return
	}
	h.view(w, r)
}

func (h *Handlers) lookAgain(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Service.Wanted(r.Context(), id); err != nil {
		if errors.Is(err, ErrNotFound) {
			fail(w, "games look again", err)
			return
		}
		webserver.Fail(w, http.StatusConflict, err.Error())
		return
	}
	h.view(w, r)
}

func (h *Handlers) pick(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := h.Service.Pick(r.Context(), id)
	if err != nil {
		fail(w, "games pick", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, d)
}

func (h *Handlers) turnDown(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Service.TurnDown(r.Context(), id); err != nil {
		fail(w, "games turn down", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := h.Service.readSettings(r.Context())
	if err != nil {
		webserver.Internal(w, "games settings", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, st)
}

func (h *Handlers) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if !webserver.Decode(w, r, &in, "send the Games settings") {
		return
	}
	st, err := h.Service.SaveSettings(r.Context(), in, webserver.ActorOr(r, database.Actor{Kind: "user", ID: 1}))
	if err != nil {
		webserver.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	webserver.WriteJSON(w, http.StatusOK, st)
}
