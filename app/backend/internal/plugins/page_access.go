package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"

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

// pinsName holds the pages the owner put in the sidebar, by plugin id. It is a
// file of its own because an older HolyArrs refuses a state file with a field
// it does not know, which would stop every plugin after a rollback.
const pinsName = "sidebar.json"

// pins reads the pinned pages; a missing or damaged file pins nothing. The map
// is never nil. An error means the file is there but could not be read now, so
// nothing may be written over it.
func (s *Store) pins() (map[string][]string, error) {
	m := map[string][]string{}
	data, err := os.ReadFile(filepath.Join(s.dir, pinsName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return m, err
	}
	if json.Unmarshal(data, &m) != nil || m == nil {
		return map[string][]string{}, nil
	}
	return m, nil
}

// savePins writes the pinned pages; the caller holds s.mu.
func (s *Store) savePins(m map[string][]string) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, pinsName)
	if err := writeState(path+".new", data); err != nil {
		os.Remove(path + ".new")
		return fmt.Errorf("saving the sidebar pages: %w", err)
	}
	return os.Rename(path+".new", path)
}

// PinnedPages is the pages the owner put in the sidebar, by plugin id.
func (e *Engine) PinnedPages() map[string][]string {
	if e.init() != nil {
		return nil
	}
	m, _ := e.store.pins()
	return m
}

// SetPagePinned puts page of id in the sidebar or takes it out. It never
// changes who may open the page.
func (s *Store) SetPagePinned(id, page string, pinned bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.Load()
	if err != nil {
		return err
	}
	if _, ok := st.Plugins[id]; !ok {
		return fmt.Errorf("%w: %s", ErrNotInstalled, id)
	}
	m, err := s.pins()
	if err != nil {
		return fmt.Errorf("reading the sidebar pages: %w", err)
	}
	m[id] = slices.DeleteFunc(m[id], func(v string) bool { return v == page })
	if pinned {
		m[id] = append(m[id], page)
	}
	if len(m[id]) == 0 {
		delete(m, id)
	}
	return s.savePins(m)
}

func (h *Handlers) pageAccess(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var in struct {
		PageAccess
		Pinned *bool `json:"pinned"`
	}
	page := r.PathValue("page")
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil || len(page) > 64 || in.Pinned == nil && in.For != "owner" && in.For != "admins" && in.For != "everyone" {
		webserver.Fail(w, http.StatusBadRequest, `send {"for": "owner"} or {"for": "everyone", "kids": true}`)
		return
	}
	err := h.Engine.init()
	if err == nil {
		if in.Pinned != nil {
			err = h.Engine.store.SetPagePinned(r.PathValue("id"), page, *in.Pinned)
		} else {
			err = h.Engine.store.SetPageAccess(r.PathValue("id"), page, in.PageAccess)
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
