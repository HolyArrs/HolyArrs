package mediafiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// countedStats is a Handlers whose Library Stats builds are counted.
func countedStats(t *testing.T) (*Handlers, *database.Store, *int) {
	t.Helper()
	s, _ := openTest(t, database.Options{})
	h := &Handlers{Deps: Deps{Store: s}}
	builds := 0
	h.stats.build = func(ctx context.Context, s *database.Store, shown func(string) bool) (LibraryStats, error) {
		builds++
		return LibraryStatsOf(ctx, s, shown)
	}
	return h, s, &builds
}

func getStats(t *testing.T, h *Handlers, etag string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/library/stats", nil)
	if etag != "" {
		r.Header.Set("If-None-Match", etag)
	}
	w := httptest.NewRecorder()
	h.libraryStats(w, r)
	return w
}

func TestLibraryStatsKeptUntilAWrite(t *testing.T) {
	h, s, builds := countedStats(t)
	statsFile(t, s, "movie", "Dune", Quality{}, map[string]any{"inspection_status": "complete", "video_codec": "hevc"})
	first := getStats(t, h, "")
	if first.Code != http.StatusOK || *builds != 1 {
		t.Fatalf("first: %d, %d builds", first.Code, *builds)
	}
	second := getStats(t, h, "")
	if second.Code != http.StatusOK || *builds != 1 || second.Body.String() != first.Body.String() {
		t.Fatalf("second call counted the files again: %d builds", *builds)
	}
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if again := getStats(t, h, etag); again.Code != http.StatusNotModified || *builds != 1 {
		t.Fatalf("revisit: %d, %d builds", again.Code, *builds)
	}

	// Queue bookkeeping alone leaves every counted table as it was.
	if err := s.WriteBookkeeping(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO jobs (created_at,created_by,updated_at,updated_by,kind,run_after,asked_by)
			VALUES ('2026-01-01','{}','2026-01-01','{}','fixture','2026-01-01','{}')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if getStats(t, h, ""); *builds != 1 {
		t.Fatalf("a queued job counted the files again: %d builds", *builds)
	}

	statsFile(t, s, "movie", "Heat", Quality{}, map[string]any{})
	third := getStats(t, h, etag)
	if third.Code != http.StatusOK || *builds != 2 {
		t.Fatalf("after a new file: %d, %d builds", third.Code, *builds)
	}
	var st LibraryStats
	if err := json.Unmarshal(third.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if got := kindOf(t, st, "movies"); got.Files != 2 {
		t.Fatalf("kept the old reply: %+v", got)
	}
}

// Every change that moves a count builds the reply again, including one made
// through the bookkeeping lane and one that only turns a part off.
func TestLibraryStatsKeptReplyFollowsEveryChange(t *testing.T) {
	exec := func(q string) func(*testing.T, *database.Store, *Handlers) {
		return func(t *testing.T, s *database.Store, _ *Handlers) {
			if err := s.Write(t.Context(), func(tx *sql.Tx) error { _, err := tx.Exec(q); return err }); err != nil {
				t.Fatal(err)
			}
		}
	}
	cases := map[string]func(*testing.T, *database.Store, *Handlers){
		"file added": func(t *testing.T, s *database.Store, _ *Handlers) {
			statsFile(t, s, "movie", "Heat", Quality{}, map[string]any{})
		},
		"file gone":         exec(`UPDATE files SET state = 'missing'`),
		"file replaced":     exec(`UPDATE files SET state = 'replaced'`),
		"file size changed": exec(`UPDATE files SET size = 900`),
		"file deleted":      exec(`DELETE FROM slots; DELETE FROM files`),
		"slot let go":       exec(`UPDATE slots SET file_id = NULL`),
		"media facts read":  exec(`UPDATE files SET media_info = json_set(media_info, '$.video_codec', 'av1')`),
		"quality changed":   exec(`UPDATE files SET quality = json_set(quality, '$.source', 'mp3')`),
		"title kind":        exec(`UPDATE titles SET kind = 'show'`),
		"title removed":     exec(`UPDATE titles SET state = 'removed'`),
		"facts through bookkeeping": func(t *testing.T, s *database.Store, _ *Handlers) {
			if err := s.WriteBookkeeping(t.Context(), func(tx *sql.Tx) error {
				_, err := tx.Exec(`UPDATE files SET media_info = json_set(media_info, '$.resolution', '720p')`)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		},
		"part turned off": func(_ *testing.T, _ *database.Store, h *Handlers) {
			h.KindShown = func(kind string) bool { return kind != "movie" }
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			h, s, builds := countedStats(t)
			statsFile(t, s, "movie", "Dune", Quality{}, map[string]any{"inspection_status": "complete", "video_codec": "hevc", "resolution": "1080p"})
			statsFile(t, s, "artist", "Bjork", Quality{Source: "flac"}, map[string]any{})
			before, err := h.keptLibraryStats(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.keptLibraryStats(t.Context()); err != nil || *builds != 1 {
				t.Fatalf("not kept: %d builds, %v", *builds, err)
			}
			change(t, s, h)
			got, err := h.keptLibraryStats(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			want, err := LibraryStatsOf(t.Context(), s, h.KindShown)
			if err != nil {
				t.Fatal(err)
			}
			if *builds != 2 || !reflect.DeepEqual(got, want) || reflect.DeepEqual(got, before) {
				t.Fatalf("%d builds\ngot  %+v\nwant %+v", *builds, got, want)
			}
		})
	}
}

// A count that a write overtook keeps nothing, so it cannot replace the
// reply a newer call kept after that write.
func TestLibraryStatsOvertakenCountKeepsNothing(t *testing.T) {
	h, s, builds := countedStats(t)
	statsFile(t, s, "movie", "Dune", Quality{}, map[string]any{})
	count := h.stats.build
	h.stats.build = func(ctx context.Context, s *database.Store, shown func(string) bool) (LibraryStats, error) {
		st, err := count(ctx, s, shown)
		if *builds == 1 {
			statsFile(t, s, "movie", "Heat", Quality{}, map[string]any{})
			if _, err := h.keptLibraryStats(ctx); err != nil {
				t.Fatal(err)
			}
		}
		return st, err
	}
	if _, err := h.keptLibraryStats(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := h.keptLibraryStats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if *builds != 2 || kindOf(t, st, "movies").Files != 2 {
		t.Fatalf("the overtaken count replaced the newer reply: %d builds, %+v", *builds, st)
	}
}

// With no revision to key on (no main database, or a commit in flight)
// nothing is kept.
func TestLibraryStatsNotKeptWithoutARevision(t *testing.T) {
	builds := 0
	h := &Handlers{}
	h.stats.build = func(context.Context, *database.Store, func(string) bool) (LibraryStats, error) {
		builds++
		return LibraryStats{Kinds: []LibraryKindStats{}}, nil
	}
	for range 2 {
		if _, err := h.keptLibraryStats(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if builds != 2 {
		t.Fatalf("kept a reply with no revision: %d builds", builds)
	}
}
