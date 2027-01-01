package requests

import (
	"net/http"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

func (h *AskHandlers) getMyAlerts(w http.ResponseWriter, r *http.Request) {
	t, err := ReadTargets(r.Context(), h.Store.Read(), h.Person(r).UserID)
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, t)
}

func (h *AskHandlers) putMyAlerts(w http.ResponseWriter, r *http.Request) {
	var t Targets
	if !webserver.Decode(w, r, &t, `send {"email": "...", "discord_id": "...", "pushover_key": "...", "new_episodes": true}`) {
		return
	}
	t.DiscordID = strings.TrimSpace(t.DiscordID)
	me := h.Person(r)
	was, err := ReadTargets(r.Context(), h.Store.Read(), me.UserID)
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	if err := SaveTargets(r.Context(), h.Store, me.UserID, t); err != nil {
		h.askError(w, err)
		return
	}
	t, err = ReadTargets(r.Context(), h.Store.Read(), me.UserID)
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	if on := func(p *bool) bool { return p != nil && *p }; h.LeftEmails != nil && on(was.PluginEmail) && !on(t.PluginEmail) {
		h.LeftEmails(r, me)
	}
	webserver.WriteJSON(w, http.StatusOK, t)
}
