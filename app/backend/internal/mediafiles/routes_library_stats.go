package mediafiles

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// statsCache keeps the last Library Stats reply for one Store.HomeTag
// revision and one set of shown kinds. Writes that HomeTag ignores touch none
// of the counted tables, so any change to a file, version, Slot or title
// builds the reply again.
type statsCache struct {
	mu    sync.Mutex
	key   string
	stats LibraryStats
	// build counts the files (nil: LibraryStatsOf).
	build func(context.Context, *database.Store, func(string) bool) (LibraryStats, error)
}

// libraryStats answers the Library's files by fact for the kinds whose part is on.
func (h *Handlers) libraryStats(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("bucket") {
		h.libraryStatFiles(w, r)
		return
	}
	st, err := h.keptLibraryStats(r.Context())
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	webserver.WriteTaggedJSON(w, r, st)
}

// keptLibraryStats is LibraryStatsOf, kept until the next relevant write or
// a part going on or off. The reply is shared with the cache, so callers only
// read it.
func (h *Handlers) keptLibraryStats(ctx context.Context) (LibraryStats, error) {
	c := &h.stats
	var shown []string
	for _, k := range statKinds {
		if h.KindShown == nil || h.KindShown(k.title) {
			shown = append(shown, k.title)
		}
	}
	rev := h.Store.HomeTag()
	key := ""
	if rev != "" {
		key = rev + ":" + strings.Join(shown, ",")
	}
	c.mu.Lock()
	if key != "" && c.key == key {
		st := c.stats
		c.mu.Unlock()
		return st, nil
	}
	build := c.build
	c.mu.Unlock()
	if build == nil {
		build = LibraryStatsOf
	}
	st, err := build(ctx, h.Store, func(kind string) bool { return slices.Contains(shown, kind) })
	if err != nil {
		return st, err
	}
	// Keep it only when no relevant write started or finished during the
	// read, so a slow count never replaces a newer kept reply.
	if key != "" && h.Store.HomeTag() == rev {
		c.mu.Lock()
		c.key, c.stats = key, st
		c.mu.Unlock()
	}
	return st, nil
}

func (h *Handlers) libraryStatFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	value, kindName, factKey := q.Get("bucket"), q.Get("kind"), q.Get("fact")
	kindIndex := slices.IndexFunc(statKinds, func(k struct{ title, name string }) bool { return k.name == kindName })
	factIndex := slices.IndexFunc(statFacts, func(f statFact) bool { return f.key == factKey })
	after, err := libraryCopyInt(r, "after", 0)
	if err != nil || kindIndex < 0 || factIndex < 0 || !statValue.MatchString(value) {
		webserver.Fail(w, http.StatusBadRequest, "no such page")
		return
	}
	kind, fact := statKinds[kindIndex].title, statFacts[factIndex]
	if (h.KindShown != nil && !h.KindShown(kind)) || (fact.video && kind == "artist") {
		webserver.Fail(w, http.StatusBadRequest, "that part is off")
		return
	}
	page, err := libraryStatFiles(r.Context(), h.Store, kind, fact, value, int64(after))
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, page)
}
