package arrapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// brokenCopy finds the file a failed grab is about: the one the body names, or
// the only one the grab was for. nil means HolyArrs cannot tell, or may not
// replace it: a season pack without a file named, a copy replaced since, a
// protected one or one in a look-only folder. A file named in the body that
// cannot be replaced is answered here, before anything changes.
func (h *handler) brokenCopy(w http.ResponseWriter, r *http.Request, e database.Event) (*mediafiles.DownloadCopy, bool) {
	ctx, db := r.Context(), h.Store.Read()
	var in struct {
		EpisodeFileID int64 `json:"episodeFileId"`
		MovieFileID   int64 `json:"movieFileId"`
	}
	// The old apps send no body.
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, bodyMax)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		message(w, http.StatusBadRequest, "the body is not valid JSON for this route")
		return nil, false
	}
	named := in.MovieFileID
	if h.side == "sonarr" {
		named = in.EpisodeFileID
	}
	var copies []mediafiles.DownloadCopy
	var d domain.Download
	if e.DownloadID != nil {
		err := database.Get(ctx, db, "downloads", *e.DownloadID, &d)
		if err != nil && !errors.Is(err, database.ErrNotFound) {
			internalError(w, err)
			return nil, false
		}
		if copies, err = mediafiles.CopiesOfDownload(ctx, db, *e.DownloadID, *e.TitleID); err != nil {
			internalError(w, err)
			return nil, false
		}
	}
	at := slices.IndexFunc(copies, func(c mediafiles.DownloadCopy) bool {
		if named != 0 {
			return c.File.ID == named
		}
		return len(d.SlotIDs) > 0 && !slices.ContainsFunc(d.SlotIDs, func(id int64) bool { return !slices.Contains(c.Placed, id) })
	})
	why := ""
	switch {
	case at < 0:
		why = "This file did not come from this grab, or another copy has replaced it"
	case copies[at].File.Protected:
		why = "This file is protected in HolyArrs, so it is not replaced"
	case mediafiles.SlotLookOnly(ctx, db, copies[at].SlotIDs[0]):
		why = "This file is in a look-only Library folder, so it is not replaced"
	}
	switch {
	case why == "":
		return &copies[at], true
	case named != 0:
		message(w, http.StatusConflict, why)
		return nil, false
	}
	return nil, true
}

// replaceBroken turns the Release down, marks the file as damaged in the same
// write, and searches the Slots that hold it, and no others.
func (h *handler) replaceBroken(w http.ResponseWriter, r *http.Request, relID int64, c mediafiles.DownloadCopy, reason string) {
	ctx, by := r.Context(), actor(r)
	err := h.Search.TurnDownIf(ctx, relID, 0, reason, by, func(tx *sql.Tx) error {
		return mediafiles.MarkDamagedTx(ctx, tx, c.File.ID, time.Now(), by)
	})
	if errors.Is(err, database.ErrNotFound) {
		message(w, http.StatusConflict, "The file changed in the meantime; try again")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	for _, id := range c.SlotIDs {
		if _, _, err := h.Queue.Enqueue(ctx, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: id}, map[string]any{"by_hand": true}, "hand_search_slot:"+itoa(id), by); err != nil {
			internalError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}
