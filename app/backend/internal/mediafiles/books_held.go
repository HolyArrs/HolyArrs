package mediafiles

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// heldBackPaths are the routes whose {id} can be of a book, by their start.
var heldBackPaths = []struct{ start, what string }{
	{"/api/v1/titles/{id}", "title"},
	{"/api/v1/downloads/{id}", "download"},
	{"/api/v1/releases/{id}", "release"},
	{"/api/v1/release-files/{id}", "release"},
	{"/api/v1/turned-down/{id}", "release"},
	{"/api/v1/needs-decision/{id}", "slot"},
	{"/api/v1/files/{id}", "file"},
	{"/api/v1/subtitles/{id}", "subtitle"},
	{"/api/v1/reports/{id}", "report"},
	{"/api/v1/held/{id}", "release"},
}

// bareIDs are the query words that hold an id without saying so in their name,
// by route. Elsewhere such a word is a flag or a number: files=1 asks for the
// files along with a list, and "version" is the format of a data pack.
var bareIDs = map[string]map[string]string{
	"/api/v1/events":                    {"title": "title"},
	"/api/v1/media-servers/watch-links": {"title": "title"},
	"/api/v1/subtitles/missing":         {"title": "title"},
}

// heldBackBody is the most of a request's body BooksGate reads.
const heldBackBody = 1 << 20

// BooksGate answers 404 while the books switch is off to a request that
// names a row of a book, in its address or in what it sends, as if the row
// were not there. Lists leave books out by themselves.
func (h *Handlers) BooksGate(m *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if startup.FeatureOn(startup.Books) || h.Store == nil || !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		_, pattern := m.Handler(r)
		if h.RouteUsable != nil {
			// Who may not use the route gets its own answer first.
			if _, signed := webserver.From(r.Context()); signed && !h.RouteUsable(r, pattern) {
				next.ServeHTTP(w, r)
				return
			}
		}
		of, err := h.namesBook(r, pattern)
		if err != nil {
			webserver.Internal(w, "api", err)
			return
		}
		if of {
			webserver.Fail(w, http.StatusNotFound, "not found")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handlers) namesBook(r *http.Request, pattern string) (bool, error) {
	ctx := r.Context()
	if any, err := anyBooks(ctx, h.Store.Read()); err != nil || !any {
		return false, err
	}
	_, path, _ := strings.Cut(pattern, " ")
	for _, p := range heldBackPaths {
		if path == p.start || strings.HasPrefix(path, p.start+"/") {
			if of, err := h.ofBook(ctx, p.what, pathValue(pattern, r.URL.Path, "{id}")); err != nil || of {
				return of, err
			}
		}
	}
	for k, vs := range r.URL.Query() {
		if what := h.namedBy(path, k); what != "" {
			for _, v := range vs {
				for id := range strings.SplitSeq(v, ",") {
					if of, err := h.ofBook(ctx, what, id); err != nil || of {
						return of, err
					}
				}
			}
		}
	}
	if r.Body == nil || r.Method == http.MethodGet {
		return false, nil
	}
	sent, err := io.ReadAll(io.LimitReader(r.Body, heldBackBody))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(sent), r.Body), r.Body}
	if err != nil {
		return false, nil // the route reads on and says so
	}
	var body any
	if json.Unmarshal(sent, &body) != nil {
		return false, nil
	}
	return h.bookIn(ctx, path, "", body)
}

// namedBy is what the id under a key names on a route, "" when the key holds
// no id of a row that can be a book's.
func (h *Handlers) namedBy(path, key string) string {
	if key == "ids" {
		switch {
		case strings.HasPrefix(path, "/api/v1/titles/"):
			return "title"
		case strings.HasPrefix(path, "/api/v1/holding/"):
			return "file"
		}
		return ""
	}
	if what := bareIDs[path][key]; what != "" {
		return what
	}
	what, named := strings.CutSuffix(strings.TrimSuffix(key, "s"), "_id")
	if !named || h.rowSQL(what) == "" {
		return ""
	}
	return what
}

// bookIn looks through sent JSON for the id of a book's row.
func (h *Handlers) bookIn(ctx context.Context, path, key string, v any) (bool, error) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			// The routes' JSON decoder takes a key in any case. Upper case
			// first, so the letters that only fold to s or k are met too.
			k = strings.ToLower(strings.ToUpper(k))
			if of, err := h.bookIn(ctx, path, k, val); err != nil || of {
				return of, err
			}
		}
	case []any:
		for _, val := range x {
			if of, err := h.bookIn(ctx, path, key, val); err != nil || of {
				return of, err
			}
		}
	case float64:
		if what := h.namedBy(path, key); what != "" {
			return h.ofBook(ctx, what, int64(x))
		}
	}
	return false, nil
}
