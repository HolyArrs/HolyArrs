package ai

import (
	"net/http"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// The calendar route stops before its "to" day, so the tool asks for the day
// after the last one the AI app wants.
func TestCalendarToolIncludesLastDay(t *testing.T) {
	g := newRig(t)
	g.h.SetClock(func() time.Time { return time.Date(2026, 12, 27, 23, 30, 0, 0, time.UTC) })
	from, to := "", ""
	g.h.Inner = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/calendar" {
			t.Errorf("asked %s", r.URL.Path)
		}
		from, to = r.URL.Query().Get("from"), r.URL.Query().Get("to")
		webserver.WriteJSON(w, http.StatusOK, map[string]any{"dates": []any{}})
	})
	for _, c := range []struct {
		name string
		args map[string]any
		to   string
	}{
		{"tomorrow", map[string]any{"days": 1.0}, "2026-12-29"},
		{"over the new year", map[string]any{"days": 8.0}, "2027-01-05"},
		{"the most", map[string]any{"days": 60.0}, "2027-02-26"},
		{"no number", map[string]any{}, "2027-01-11"},
		{"too few", map[string]any{"days": 0.0}, "2027-01-11"},
		{"too many", map[string]any{"days": 90.0}, "2027-02-26"},
	} {
		if _, msg, isErr := g.tool("calendar", c.args); isErr {
			t.Fatalf("%s: %s", c.name, msg)
		}
		if from != "2026-12-27" || to != c.to {
			t.Errorf("%s: asked %s to %s, want 2026-12-27 to %s", c.name, from, to, c.to)
		}
	}
}
