package library

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// LocalFilesHandlers serve the saved artwork and details files routes.
// They exist only while the held-back switch is on.
type LocalFilesHandlers struct {
	Store *database.Store
	Lib   *Service
}

// Routes registers the routes when the feature is switched on.
func (h *LocalFilesHandlers) Routes(m *http.ServeMux) {
	if !startup.FeatureOn(startup.LocalArtworkNFO) {
		return
	}
	m.HandleFunc("GET /api/v1/settings/local-files", h.get)                 // the saved files choices
	m.HandleFunc("PUT /api/v1/settings/local-files", h.put)                 // change only the choices sent
	m.HandleFunc("POST /api/v1/local-files/fill", h.queue(LocalMissing))    // save the missing files of one title or the Library
	m.HandleFunc("POST /api/v1/local-files/refresh", h.queue(LocalRefresh)) // write again the unchanged files HolyArrs saved
	m.HandleFunc("GET /api/v1/local-files/skipped", h.skipped)              // files that could not be saved, and why
}

// localFilesView is the choices with what the page offers for them.
type localFilesView struct {
	LocalFiles
	ArtworkKinds []string `json:"artwork_kinds"`
	Languages    []string `json:"languages"`
}

func (h *LocalFilesHandlers) view(c LocalFiles) localFilesView {
	return localFilesView{LocalFiles: c, ArtworkKinds: ArtKinds, Languages: metadata.TextLanguages()}
}

func (h *LocalFilesHandlers) get(w http.ResponseWriter, r *http.Request) {
	c, err := ReadLocalFiles(r.Context(), h.Store.Read())
	if err != nil {
		webserver.Internal(w, "library", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, h.view(c))
}

// put saves only the choices the body names; the others keep their value.
func (h *LocalFilesHandlers) put(w http.ResponseWriter, r *http.Request) {
	var body json.RawMessage
	if !webserver.Decode(w, r, &body, ErrLocalField.Error()) {
		return
	}
	by := webserver.ActorOr(r, database.Actor{Kind: "user", ID: 1})
	c, _, err := h.Lib.SaveLocalChoices(r.Context(), body, by)
	if err != nil {
		webserver.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	webserver.WriteJSON(w, http.StatusOK, h.view(c))
}

// queue starts a run over one title (title_id) or the whole Library.
func (h *LocalFilesHandlers) queue(mode string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			TitleID int64 `json:"title_id"`
		}
		if !webserver.DecodeOptional(w, r, &body, `send nothing for the whole Library, or {"title_id": <id>} for one title`) {
			return
		}
		if body.TitleID < 0 {
			webserver.Fail(w, http.StatusBadRequest, "title_id must be a title's id")
			return
		}
		if body.TitleID > 0 {
			var t mediafiles.Title
			if database.Get(r.Context(), h.Store.Read(), "titles", body.TitleID, &t) != nil || t.Kind != "movie" && t.Kind != "show" {
				webserver.Fail(w, http.StatusNotFound, "no movie or show with that id")
				return
			}
		}
		by := webserver.ActorOr(r, database.Actor{Kind: "user", ID: 1})
		id, err := h.Lib.QueueLocalFiles(r.Context(), body.TitleID, mode, by)
		if errors.Is(err, ErrLocalFilesOff) {
			webserver.Fail(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			webserver.Internal(w, "library", err)
			return
		}
		webserver.WriteJSON(w, http.StatusAccepted, map[string]any{"job_id": id})
	}
}

// localSkipView is one file that could not be saved.
type localSkipView struct {
	TitleID   int64  `json:"title_id"`
	TitleName string `json:"title_name"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	Tries     int    `json:"tries"`
	UpdatedAt string `json:"updated_at"`
	// Refresh says the file is HolyArrs' saved one and only its refresh
	// failed: Refresh tries it again, Fill missing does not.
	Refresh bool `json:"refresh"`
}

func (h *LocalFilesHandlers) skipped(w http.ResponseWriter, r *http.Request) {
	ctx, db := r.Context(), h.Store.Read()
	var only int64
	if v := r.URL.Query().Get("title_id"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			webserver.Fail(w, http.StatusBadRequest, "title_id must be a title's id")
			return
		}
		only = n
	}
	var recs []localRecord
	var err error
	if only > 0 {
		var all []localRecord
		if all, err = localRecordsOf(ctx, db, only); err == nil {
			for _, rec := range all {
				if rec.failed() {
					recs = append(recs, rec)
				}
			}
		}
	} else {
		recs, err = skippedLocal(ctx, db, 200)
	}
	if err != nil {
		webserver.Internal(w, "library", err)
		return
	}
	names := map[int64]string{}
	out := []localSkipView{}
	for _, rec := range recs {
		name, ok := names[rec.TitleID]
		if !ok {
			var t mediafiles.Title
			if database.Get(ctx, db, "titles", rec.TitleID, &t) == nil {
				name = t.Name
			}
			names[rec.TitleID] = name
		}
		out = append(out, localSkipView{TitleID: rec.TitleID, TitleName: name, Kind: rec.Kind, Name: rec.Name, Reason: rec.Reason, Tries: rec.Tries, UpdatedAt: rec.UpdatedAt, Refresh: rec.State == "saved"})
	}
	webserver.WriteJSON(w, http.StatusOK, out)
}
