package discover

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestMetrics(t *testing.T) {
	s := homeStore(t)
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		m := mediafiles.Title{Kind: "movie", Name: "Secret Title", SortName: "secret title", MetadataSource: "tmdb", WhyAdded: "by_hand", State: "active", NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", Status: "released"}
		ins := func(table string, v any) error { _, err := database.Insert(tx, table, v, domain.System); return err }
		if err := ins("titles", &m); err != nil {
			return err
		}
		v := mediafiles.Version{TitleID: m.ID, Label: "Main", IsMain: true, LibraryFolderID: 1, PickRulesID: 1, FolderName: "x"}
		if err := ins("versions", &v); err != nil {
			return err
		}
		it := mediafiles.Item{TitleID: m.ID, Kind: "movie", KeepUpToDate: true}
		if err := ins("items", &it); err != nil {
			return err
		}
		return ins("slots", &mediafiles.Slot{ItemID: it.ID, VersionID: v.ID, State: "better_wanted"})
	})
	if err != nil {
		t.Fatal(err)
	}
	m := http.NewServeMux()
	testHandlers(s, metadata.Lab()).Routes(m)
	get := func(via string) (int, string) {
		r := httptest.NewRequest("GET", "/metrics", nil)
		r = r.WithContext(webserver.ContextWith(r.Context(), webserver.Caller{UserID: 1, Role: webserver.RoleOwner, Via: via, Perms: webserver.AllPerms}))
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	t.Setenv(MetricsEnv, "")
	if code, _ := get("api_key"); code != http.StatusNotFound {
		t.Fatalf("off: %d", code)
	}
	t.Setenv(MetricsEnv, "1")
	for _, via := range []string{"session", "local", "plugin"} {
		if code, _ := get(via); code != http.StatusUnauthorized {
			t.Fatalf("%s: %d", via, code)
		}
	}
	bare := httptest.NewRecorder()
	m.ServeHTTP(bare, httptest.NewRequest("GET", "/metrics", nil))
	if bare.Code != http.StatusUnauthorized {
		t.Fatalf("no caller: %d", bare.Code)
	}
	code, body := get("api_key")
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	for _, want := range []string{
		`holyarrs_health_problems{level="error"} 0`,
		`holyarrs_downloads{state="stalled"} 0`,
		`holyarrs_library_titles{kind="movie"} 1`,
		`holyarrs_missing{kind="episode"} 0`,
		`holyarrs_below_good_enough{kind="movie"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("no %s in\n%s", want, body)
		}
	}
	if strings.Contains(strings.ToLower(body), "secret") {
		t.Error("a title name is in the metrics")
	}
}
