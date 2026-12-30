package arrapi

import "net/http"

// extraFiles answers Radarr's extra file list. HolyArrs keeps no separate
// extra files beside a movie's file, so the list is empty. Ruddarr asks
// for it beside /moviefile and treats either call failing as the whole
// Files section failing.
func (h *handler) extraFiles(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []any{})
}

// manualImport answers the files an old app could import by hand. HolyArrs
// imports finished downloads itself, and a download that needs a person is
// decided in HolyArrs, so there are no files waiting for an old app to
// import.
func (h *handler) manualImport(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []any{})
}
