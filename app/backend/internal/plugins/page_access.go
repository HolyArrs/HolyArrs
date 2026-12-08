package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// PageAccess is the owner's choice of who may open one plugin page: For is
// "admins" or "everyone", and Kids lets people with an age limit in too.
type PageAccess struct {
	For  string `json:"for"`
	Kids bool   `json:"kids,omitempty"`
}

// PageAccess is the choice for each page of id; empty means only the owner.
func (e *Engine) PageAccess(id string) map[string]PageAccess {
	if e.init() != nil {
		return nil
	}
	p, err := e.installed(id)
	if err != nil {
		return nil
	}
	return p.Pages
}

// SetPageAccess records who may open page of id. "owner" clears the choice.
func (s *Store) SetPageAccess(id, page string, a PageAccess) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.Load()
	if err != nil {
		return err
	}
	p, ok := st.Plugins[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotInstalled, id)
	}
	if a.For == "owner" {
		delete(p.Pages, page)
	} else {
		if p.Pages == nil {
			p.Pages = map[string]PageAccess{}
		}
		a.Kids = a.Kids && a.For == "everyone"
		p.Pages[page] = a
	}
	return s.save(st)
}

func (h *Handlers) pageAccess(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var a PageAccess
	page := r.PathValue("page")
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&a); err != nil || len(page) > 64 || a.For != "owner" && a.For != "admins" && a.For != "everyone" {
		webserver.Fail(w, http.StatusBadRequest, `send {"for": "owner", "admins" or "everyone", "kids": false}`)
		return
	}
	err := h.Engine.init()
	if err == nil {
		err = h.Engine.store.SetPageAccess(r.PathValue("id"), page, a)
	}
	switch {
	case errors.Is(err, ErrNotInstalled):
		webserver.Fail(w, http.StatusNotFound, "no such plugin")
	case err != nil:
		webserver.Internal(w, "plugins", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
