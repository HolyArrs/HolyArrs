package main

import (
	"context"
	"net/http"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

type movieGridKeyContext struct{}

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
	if key != "" {
		if webserver.Unchanged(w, r, key) {
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), movieGridKeyContext{}, key))
	}
	ctx, closeRead, err := a.s.Store.BeginRead(r.Context())
	if err != nil {
		if r.Context().Err() == nil {
			webserver.Internal(w, "api", err)
		}
		return
	}
	defer closeRead()
	a.movieGrid(movieGridWriter{w, closeRead}, r.WithContext(ctx))
}

func (a *handlers) writeMovieGrid(w http.ResponseWriter, r *http.Request, body any, rows []gridTitle) {
	key, _ := r.Context().Value(movieGridKeyContext{}).(string)
	if key != "" && key == a.moviePageCacheKey(r) && movieGridRowsStable(rows) {
		webserver.WriteKeyedJSON(w, r, key, body)
		return
	}
	webserver.WriteTaggedJSON(w, r, body)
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

// Release the snapshot before transferring the response to a slow client.
type movieGridWriter struct {
	http.ResponseWriter
	closeRead func()
}

func (w movieGridWriter) WriteHeader(status int) {
	w.closeRead()
	w.ResponseWriter.WriteHeader(status)
}

func (w movieGridWriter) Write(b []byte) (int, error) {
	w.closeRead()
	return w.ResponseWriter.Write(b)
}
