package library

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// ThemeSongHandlers serve the theme song settings, a title's theme and Fill
// missing themes. The wiring registers them only while the theme_songs
// switch is on.
type ThemeSongHandlers struct {
	Themes *ThemeSongs
}

// Routes registers the theme song routes.
func (h *ThemeSongHandlers) Routes(m *http.ServeMux) {
	m.HandleFunc("GET /api/v1/settings/theme-songs", h.getSettings)
	m.HandleFunc("PUT /api/v1/settings/theme-songs", h.putSettings)
	m.HandleFunc("GET /api/v1/titles/{id}/theme-song", h.getTitle)
	m.HandleFunc("POST /api/v1/titles/{id}/theme-song", h.findTitle)
	m.HandleFunc("POST /api/v1/titles/{id}/theme-song/choose", h.chooseTitle)
	m.HandleFunc("GET /api/v1/titles/{id}/theme-song/candidates/{candidate}/preview", h.preview)
	m.HandleFunc("PUT /api/v1/titles/{id}/theme-song/file", h.putFile)
	m.HandleFunc("POST /api/v1/theme-songs/fill", h.fill)
}

func (h *ThemeSongHandlers) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := ReadThemeSongSettings(r.Context(), h.Themes.Store.Read())
	if err != nil {
		webserver.Fail(w, http.StatusInternalServerError, "could not read the setting")
		return
	}
	webserver.WriteJSON(w, http.StatusOK, s)
}

// putSettings changes only the values the body names, so a client that
// knows one of them never resets the other.
func (h *ThemeSongHandlers) putSettings(w http.ResponseWriter, r *http.Request) {
	var c ThemeSongChange
	if !webserver.Decode(w, r, &c, `send {"movies": true} or {"shows": false}, or both`) {
		return
	}
	s, err := SaveThemeSongSettings(r.Context(), h.Themes.Store, c, webserver.RequestActor(r))
	if err != nil {
		webserver.Fail(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	webserver.WriteJSON(w, http.StatusOK, s)
}

// themeCandidateView is a candidate as the web app sees it: never its
// download address.
type themeCandidateView struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Title    string `json:"title"`
	Track    string `json:"track"`
	Year     int    `json:"year,omitempty"`
	Page     string `json:"page"`
}

// themeSongView is a title's theme song: state "" (not looked for),
// queued, saved, present, choose, none or failed.
type themeSongView struct {
	State string `json:"state"`
	// On says Download theme songs is on for the title's kind.
	On bool `json:"on"`
	// Can says the title has a folder of its own to put a theme in; Reason
	// says why not: no_folder, look_only or shared.
	Can        bool                 `json:"can"`
	Reason     string               `json:"reason,omitempty"`
	Provider   string               `json:"provider,omitempty"`
	Source     string               `json:"source_url,omitempty"`
	Candidates []themeCandidateView `json:"candidates"`
	Links      []ThemeLink          `json:"links"`
}

func titleIDOf(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		webserver.Fail(w, http.StatusNotFound, "no such title")
		return 0, false
	}
	return id, true
}

func (h *ThemeSongHandlers) view(w http.ResponseWriter, r *http.Request, id int64, status int) {
	ctx := r.Context()
	db := h.Themes.Store.Read()
	t, why, err := readThemeTitle(ctx, db, id)
	if errors.Is(err, database.ErrNotFound) {
		webserver.Fail(w, http.StatusNotFound, "no such title")
		return
	}
	if err != nil {
		webserver.Fail(w, http.StatusInternalServerError, "could not read the theme song")
		return
	}
	row, _, err := readThemeRow(ctx, db, id)
	if err != nil {
		webserver.Fail(w, http.StatusInternalServerError, "could not read the theme song")
		return
	}
	v := themeSongView{State: row.State, On: h.Themes.allowed(ctx, t.Kind), Can: why == "", Reason: why,
		Provider: row.Provider, Source: row.Source, Candidates: []themeCandidateView{}, Links: nonNilLinks(row.Links)}
	// What is in the folder now wins over what the row last saw.
	if p := themeOnDisk(t); p != "" && v.State != "saved" {
		v.State = "present"
	} else if p == "" && (v.State == "saved" || v.State == "present") {
		v.State = ""
	}
	for _, c := range row.Candidates {
		v.Candidates = append(v.Candidates, themeCandidateView{ID: c.ID, Provider: c.Provider, Title: c.Title, Track: c.Track, Year: c.Year, Page: c.Page})
	}
	webserver.WriteJSON(w, status, v)
}

func (h *ThemeSongHandlers) getTitle(w http.ResponseWriter, r *http.Request) {
	if id, ok := titleIDOf(w, r); ok {
		h.view(w, r, id, http.StatusOK)
	}
}

// findTitle is Find theme song: a look for this title's theme.
func (h *ThemeSongHandlers) findTitle(w http.ResponseWriter, r *http.Request) {
	id, ok := titleIDOf(w, r)
	if !ok {
		return
	}
	if err := h.Themes.Find(r.Context(), id, webserver.RequestActor(r)); err != nil {
		h.fail(w, err)
		return
	}
	h.view(w, r, id, http.StatusAccepted)
}

func (h *ThemeSongHandlers) chooseTitle(w http.ResponseWriter, r *http.Request) {
	id, ok := titleIDOf(w, r)
	if !ok {
		return
	}
	var body struct {
		Candidate string `json:"candidate"`
	}
	if !webserver.Decode(w, r, &body, `send {"candidate": "<a candidate's id>"}`) {
		return
	}
	if err := h.Themes.Choose(r.Context(), id, body.Candidate, webserver.RequestActor(r)); err != nil {
		h.fail(w, err)
		return
	}
	h.view(w, r, id, http.StatusAccepted)
}

// preview plays a candidate before a person chooses it: the provider's
// audio, checked as MP3, through HolyArrs.
func (h *ThemeSongHandlers) preview(w http.ResponseWriter, r *http.Request) {
	id, ok := titleIDOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	t, _, err := readThemeTitle(ctx, h.Themes.Store.Read(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	if !h.Themes.allowed(ctx, t.Kind) {
		h.fail(w, ErrThemeSongsOff)
		return
	}
	row, _, err := readThemeRow(ctx, h.Themes.Store.Read(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	c, ok := findCandidate(row.Candidates, r.PathValue("candidate"))
	if !ok || h.Themes.Finder == nil {
		h.fail(w, ErrNoCandidate)
		return
	}
	b, err := h.Themes.Finder.audio(h.Themes.still(ctx, t.Kind), c)
	if err != nil {
		webserver.Fail(w, http.StatusBadGateway, "the provider did not give playable audio")
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

// putFile takes a theme song by hand: the request body is the MP3 file.
func (h *ThemeSongHandlers) putFile(w http.ResponseWriter, r *http.Request) {
	id, ok := titleIDOf(w, r)
	if !ok {
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, ThemeSongFileLimit))
	if err != nil {
		webserver.Fail(w, http.StatusRequestEntityTooLarge, "the file is too large for a theme song")
		return
	}
	if _, err := h.Themes.SaveFile(r.Context(), id, b); err != nil {
		h.fail(w, err)
		return
	}
	h.view(w, r, id, http.StatusOK)
}

func (h *ThemeSongHandlers) fill(w http.ResponseWriter, r *http.Request) {
	job, err := h.Themes.FillMissing(r.Context(), webserver.RequestActor(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	webserver.WriteJSON(w, http.StatusAccepted, map[string]any{"job_id": job})
}

func (h *ThemeSongHandlers) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, database.ErrNotFound):
		webserver.Fail(w, http.StatusNotFound, "no such title")
	case errors.Is(err, ErrThemeSongsOff), errors.Is(err, ErrNoThemeFolder), errors.Is(err, errThemePresent):
		webserver.Fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNoCandidate):
		webserver.Fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errNotMP3):
		webserver.Fail(w, http.StatusUnsupportedMediaType, "the file is not MP3 audio")
	default:
		webserver.Fail(w, http.StatusInternalServerError, "could not do that with the theme song")
	}
}

// ThemeSongFileLimit is the largest theme song file taken by hand.
const ThemeSongFileLimit = themeAudioLimit

// IsThemeSongFilePath says p is the route that takes a theme song file by
// hand, which reads up to ThemeSongFileLimit itself instead of the app-wide
// body limit. Only that one path matches.
func IsThemeSongFilePath(p string) bool {
	rest, ok := strings.CutPrefix(p, "/api/v1/titles/")
	if !ok {
		return false
	}
	id, tail, ok := strings.Cut(rest, "/")
	if !ok || tail != "theme-song/file" || id == "" || len(id) > 18 {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
