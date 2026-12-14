package discover

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestPersonalViewKeepsComingSoonAndCalendarToFollows(t *testing.T) {
	t.Parallel()
	s := homeStore(t)
	day := time.Now().UTC().AddDate(0, 0, 3)
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		for _, name := range []string{"Followed", "Other"} {
			title := mediafiles.Title{Kind: "movie", Name: name, SortName: name, MetadataSource: "tmdb", WhyAdded: "by_hand", State: "active", NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", Status: "announced", DigitalDate: &day}
			if _, err := database.Insert(tx, "titles", &title, domain.System); err != nil {
				return err
			}
		}
		for _, q := range []string{
			`INSERT INTO users (id, name, role, state, personal_view, created_at, updated_at, created_by, updated_by, password_hash) VALUES (7, 'member', 'member', 'active', 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', '"system"', '"system"', '')`,
			`INSERT INTO follows (user_id, title_id, created_at) SELECT 7, id, '2026-01-01T00:00:00Z' FROM titles WHERE name = 'Followed'`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h := testHandlers(s, metadata.Lab())
	h.UserID = func(*http.Request) int64 { return 7 }
	h.ReadCardArt = func(context.Context, [][2]string, string) map[string]CardArtRow { return nil }
	m := http.NewServeMux()
	h.Routes(m)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.ServeHTTP(w, r.WithContext(webserver.ContextWith(r.Context(), webserver.Caller{UserID: 7, Role: webserver.RoleMember})))
	}))
	t.Cleanup(srv.Close)

	var home struct {
		Soon []HomeCard `json:"soon"`
	}
	var cal struct {
		Dates    []calendarRow `json:"dates"`
		Personal bool          `json:"personal"`
	}
	for url, out := range map[string]any{"/api/v1/home": &home, "/api/v1/calendar": &cal} {
		if err := json.Unmarshal(do(t, "GET", srv.URL+url, "", 200), out); err != nil {
			t.Fatal(err)
		}
	}
	var soon, dates []string
	for _, c := range home.Soon {
		soon = append(soon, c.Name)
	}
	for _, e := range cal.Dates {
		dates = append(dates, e.Name)
	}
	if !slices.Equal(soon, []string{"Followed"}) || !slices.Equal(dates, []string{"Followed"}) || !cal.Personal {
		t.Fatalf("soon %v, calendar %v, personal %v", soon, dates, cal.Personal)
	}
}
