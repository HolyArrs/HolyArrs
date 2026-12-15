package main

import (
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// These plain movie queries depend on main database rows, caller access and
// the current parts. Translated titles can change in the provider cache,
// and filters can depend on time or separately refreshed services.
func (a *handlers) moviePageCacheKey(r *http.Request) string {
	if metadata.TextLanguage(r) != "en" {
		return ""
	}
	q := r.URL.Query()
	for k := range q {
		switch k {
		case "kind", "offset", "limit", "view", "sort", "dir", "q":
		default:
			return ""
		}
	}
	switch q.Get("sort") {
	case "", "added", "name", "year":
	default:
		return ""
	}
	return webserver.TagFor("movie-grid", a.titleReadKey(r))
}

func (a *handlers) cachedMovieGrid(w http.ResponseWriter, r *http.Request) {
	webserver.CacheHeaders(w, "", true)
	key := a.moviePageCacheKey(r)
	if key != "" && webserver.Unchanged(w, r, key) {
		return
	}

	result, status, err := a.readMovieGrid(r)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		if status == http.StatusInternalServerError {
			webserver.Internal(w, "api", err)
		} else {
			webserver.Fail(w, status, err.Error())
		}
		return
	}
	if result.stable && key != "" && key == a.moviePageCacheKey(r) {
		webserver.WriteKeyedJSON(w, r, key, result.body)
		return
	}
	webserver.WriteTaggedJSON(w, r, result.body)
}

// Finish the snapshot before encoding or transferring a response to a slow client.
func (a *handlers) readMovieGrid(r *http.Request) (movieGridResult, int, error) {
	ctx, closeRead, err := a.s.Store.BeginRead(r.Context())
	if err != nil {
		return movieGridResult{}, http.StatusInternalServerError, err
	}
	defer closeRead()
	return a.movieGrid(r.WithContext(ctx))
}

// A chosen slot's reason can change at its wait deadline without a write.
// Its content hash still supports revalidation after building the page.
func movieGridRowsStable(rows []gridTitle) bool {
	for _, row := range rows {
		for _, slot := range row.Slots {
			if slot.State == string(mediafiles.SlotChosen) {
				return false
			}
		}
	}
	return true
}
