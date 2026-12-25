package alerts

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

func (h *Handlers) pluginReaderRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/plugin-readers", h.pluginReaders)
	m.HandleFunc("PUT /api/v1/plugin-readers", h.changePluginReader)
	m.HandleFunc("DELETE /api/v1/plugin-readers/{id}", h.deletePluginReader)
}

// pluginReaders is the owner's list of who gets emails from plugins.
func (h *Handlers) pluginReaders(w http.ResponseWriter, r *http.Request) {
	list, err := h.Sender.readerList(r.Context())
	if err != nil {
		webserver.Internal(w, "alerts", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"readers": list, "most": pluginEmailPeople})
}

func (h *Handlers) changePluginReader(w http.ResponseWriter, r *http.Request) {
	var c readerChange
	if !webserver.Decode(w, r, &c, `send {"user_id": 3, "on": true} for a person; {"id": 7, "on": false} for an address in the list; or {"address": "..."} to add one`) {
		return
	}
	given := 0
	for _, is := range []bool{c.UserID != 0, c.ID != 0, c.Address != nil} {
		if is {
			given++
		}
	}
	if given != 1 {
		webserver.Fail(w, http.StatusBadRequest, "send either user_id, id or address")
		return
	}
	switch err := h.Sender.changeReader(r.Context(), c); {
	case errors.Is(err, errReaderAddress), errors.Is(err, errReaderNoEmail):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errReaderTaken):
		webserver.Fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, errReaderGone):
		webserver.Fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		webserver.Internal(w, "alerts", err)
	default:
		h.pluginReaders(w, r)
	}
}

func (h *Handlers) deletePluginReader(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	found := false
	err := h.Store.Write(r.Context(), func(tx *sql.Tx) (err error) {
		found, err = deleteReader(tx, id)
		return err
	})
	if err != nil {
		webserver.Internal(w, "alerts", err)
		return
	}
	if !found {
		webserver.Fail(w, http.StatusNotFound, errReaderGone.Error())
		return
	}
	h.pluginReaders(w, r)
}
