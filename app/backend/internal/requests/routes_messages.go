package requests

import (
	"net/http"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

func (h *AskHandlers) listMessages(w http.ResponseWriter, r *http.Request) {
	ms, unread, err := Messages(r.Context(), h.Store.Read(), h.Person(r).UserID, askLimitParam(r, 30))
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	out := map[string]any{"messages": ms, "unread": unread}
	if mayApprove(r) {
		var n int
		q := askWaitingSQL
		if !startup.FeatureOn(startup.Books) {
			q = askWaitingNoBooksSQL
		}
		_ = h.Store.Read().QueryRowContext(r.Context(), q).Scan(&n)
		out["waiting"] = n
	}
	if MayManageReports(r) {
		out["reports_open"], _ = OpenReports(r.Context(), h.Store.Read())
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}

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
	if err := SaveTargets(r.Context(), h.Store, h.Person(r).UserID, t); err != nil {
		h.askError(w, err)
		return
	}
	t, err := ReadTargets(r.Context(), h.Store.Read(), h.Person(r).UserID)
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, t)
}

// readMessages marks the person's messages read: the ones named, or all of
// them when the call names none (no body or no ids).
func (h *AskHandlers) readMessages(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs *[]int64 `json:"ids"`
	}
	if !webserver.DecodeOptional(w, r, &in, `send {"ids": [1, 2]}, or nothing for every message`) {
		return
	}
	var err error
	if in.IDs == nil {
		err = MarkRead(r.Context(), h.Store, h.Person(r).UserID)
	} else {
		err = MarkTheseRead(r.Context(), h.Store, h.Person(r).UserID, *in.IDs)
	}
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
