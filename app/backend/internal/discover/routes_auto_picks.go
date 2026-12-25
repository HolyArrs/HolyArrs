package discover

import (
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// AutoPicksRoutes registers per-member watch-gated auto-picks endpoints.
func (h *Handlers) AutoPicksRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/explore/auto-picks", h.getAutoPicks)
	m.HandleFunc("PUT /api/v1/explore/auto-picks", h.putAutoPicks)
	m.HandleFunc("POST /api/v1/explore/auto-picks/run", h.runAutoPicksNow)
}

func (h *Handlers) getAutoPicks(w http.ResponseWriter, r *http.Request) {
	uid := h.UserID(r)
	if uid <= 0 {
		webserver.Fail(w, http.StatusUnauthorized, "sign in first")
		return
	}
	db := h.Store.Read()
	cfg, err := loadAutoPicksSettings(r.Context(), db, uid)
	if err != nil {
		webserver.Internal(w, "auto_picks", err)
		return
	}
	st, err := loadAutoPicksState(r.Context(), db, uid)
	if err != nil {
		webserver.Internal(w, "auto_picks", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, AutoPicksView{Settings: cfg, State: st})
}

func (h *Handlers) putAutoPicks(w http.ResponseWriter, r *http.Request) {
	uid := h.UserID(r)
	if uid <= 0 {
		webserver.Fail(w, http.StatusUnauthorized, "sign in first")
		return
	}
	var body AutoPicksSettings
	if !webserver.Decode(w, r, &body, "send auto-picks settings as JSON") {
		return
	}
	cfg, err := saveAutoPicksSettings(r.Context(), h.Store, uid, body, h.Actor(r), h.Explore.Now().UTC())
	if err != nil {
		webserver.Internal(w, "auto_picks", err)
		return
	}
	st, err := loadAutoPicksState(r.Context(), h.Store.Read(), uid)
	if err != nil {
		webserver.Internal(w, "auto_picks", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, AutoPicksView{Settings: cfg, State: st})
}

func (h *Handlers) runAutoPicksNow(w http.ResponseWriter, r *http.Request) {
	uid := h.UserID(r)
	if uid <= 0 {
		webserver.Fail(w, http.StatusUnauthorized, "sign in first")
		return
	}
	res, err := h.RunAutoPicks(r.Context(), uid, true)
	if err != nil {
		webserver.Internal(w, "auto_picks", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, res)
}
