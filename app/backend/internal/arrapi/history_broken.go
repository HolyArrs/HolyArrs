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
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// brokenCopy finds the file a failed grab is about: the one the body names, or
// the only one the grab was for. nil means HolyArrs cannot tell, or may not
// replace it: a season pack without a file named, also one grabbed for a single
// episode, a copy replaced since, a protected one or one in a look-only folder.
// A file named in the body that cannot be replaced is answered here, before
// anything changes.
func (h *handler) brokenCopy(w http.ResponseWriter, r *http.Request, e database.Event, rel domain.Release) (*mediafiles.DownloadCopy, bool) {
	ctx, db := r.Context(), h.Store.Read()
	key := "movieFileId"
	if h.side == "sonarr" {
		key = "episodeFileId"
	}
	// The old apps read no body here, so one that is no JSON object, whatever it
	// holds, is not read either.
	var in map[string]json.RawMessage
	var named int64
	if b, err := io.ReadAll(io.LimitReader(r.Body, bodyMax)); err == nil && json.Unmarshal(b, &in) == nil && in[key] != nil {
		if err := json.Unmarshal(in[key], &named); err != nil {
			message(w, http.StatusBadRequest, key+" must be a whole number")
			return nil, false
		}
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
	// A file is known without its id when it holds all the grab was for and every
	// episode of the release, which must not be a season pack.
	holds := slices.Concat(d.SlotIDs, rel.MatchedSlotIDs)
	all := slices.Clone(holds)
	for _, c := range copies {
		all = append(all, c.Placed...)
	}
	items, err := mediafiles.SlotItems(ctx, db, all)
	if err != nil {
		internalError(w, err)
		return nil, false
	}
	pack := h.side == "sonarr" && mediafiles.IsPack(releasename.Parse(rel.Name, releasename.Hints{Show: true}))
	at := slices.IndexFunc(copies, func(c mediafiles.DownloadCopy) bool {
		if named != 0 {
			return c.File.ID == named
		}
		return !pack && c.File.State == "present" && len(d.SlotIDs) > 0 && !slices.ContainsFunc(holds, func(id int64) bool {
			return !slices.ContainsFunc(c.Placed, func(p int64) bool { return items[p] != 0 && items[p] == items[id] })
		})
	})
	why := ""
	switch {
	case at < 0:
		why = "This file did not come from this grab, was replaced since, or could not be read"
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
// write, and searches the Slots that hold it, and no others. A file gone from
// disk needs no mark: a search by hand fills its Slots anyway.
func (h *handler) replaceBroken(w http.ResponseWriter, r *http.Request, relID int64, c mediafiles.DownloadCopy, reason string) {
	ctx, by := r.Context(), actor(r)
	err := h.Search.TurnDownIf(ctx, relID, 0, reason, by, func(tx *sql.Tx) error {
		if c.File.State == "missing" {
			return nil
		}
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
