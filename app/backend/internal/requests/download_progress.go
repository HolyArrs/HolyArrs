package requests

import (
	"context"
	"log"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// addDownloads fills Download on approved asks: only the downloads for the
// ask's own part of the title (the same part its step reads).
func (h *AskHandlers) addDownloads(ctx context.Context, vs []View) {
	if h.Progress == nil {
		return
	}
	db := h.Svc.Store.Read()
	// One read finds the titles with anything on the way, so a long list of
	// asks costs no read per ask.
	busy := map[int64]bool{}
	rows, err := db.QueryContext(ctx, busyTitlesSQL)
	if err != nil {
		log.Printf("api: asks downloads: %v", err)
		return
	}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			busy[id] = true
		}
	}
	rows.Close()
	for i := range vs {
		v := &vs[i]
		if v.State != domain.AskApproved || v.TitleID == nil || !busy[*v.TitleID] {
			continue
		}
		part, args := askPart(*v)
		ids, err := askDownloadIDs(ctx, db, part, append([]any{*v.TitleID}, args...))
		if err == nil {
			v.Download, err = h.Progress(ctx, ids)
		}
		if err != nil {
			log.Printf("api: ask %d downloads: %v", v.ID, err)
		}
	}
}
