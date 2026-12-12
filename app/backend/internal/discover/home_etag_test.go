package discover

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestHomePreQueryETagShortCircuitsAndInvalidatesOnWrite(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	kidMax := metadata.View{}
	h := &Handlers{
		Store:  s,
		UserID: func(*http.Request) int64 { return 1 },
		KidMax: func(*http.Request) metadata.View { return kidMax },
		PartOn: func(parts.Part) bool { return true },
	}

	// 1. Initial GET -> 200 with ETag.
	rec1 := httptest.NewRecorder()
	h.home(rec1, httptest.NewRequest(http.MethodGet, "/api/v1/home", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first GET status %d", rec1.Code)
	}
	tag1 := rec1.Header().Get("ETag")
	if tag1 == "" {
		t.Fatal("missing ETag header")
	}

	// 2. Repeat GET with If-None-Match -> 304 with empty body.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/home", nil)
	req2.Header.Set("If-None-Match", tag1)
	rec2 := httptest.NewRecorder()
	h.home(rec2, req2)
	if rec2.Code != http.StatusNotModified || rec2.Body.Len() != 0 {
		t.Fatalf("repeat GET: status=%d body=%d, want 304 empty", rec2.Code, rec2.Body.Len())
	}

	// 3. After a write that changes Home, the same If-None-Match gets 200 with a new ETag.
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "titles", &mediafiles.Title{Kind: "movie", Name: "New", SortName: "new", MetadataSource: "tmdb", WhyAdded: "by_hand", State: "active", NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none", Status: "released"}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/home", nil)
	req3.Header.Set("If-None-Match", tag1)
	rec3 := httptest.NewRecorder()
	h.home(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("post-write GET status %d, want 200", rec3.Code)
	}
	tag3 := rec3.Header().Get("ETag")
	if tag3 == "" || tag3 == tag1 {
		t.Fatalf("post-write ETag did not change: old=%q new=%q", tag1, tag3)
	}

	// 4. Different viewer (Kid) must not match Owner's ETag.
	kidMax = metadata.View{Max: "PG"}
	req4 := httptest.NewRequest(http.MethodGet, "/api/v1/home", nil)
	req4.Header.Set("If-None-Match", tag3)
	rec4 := httptest.NewRecorder()
	h.home(rec4, req4)
	if rec4.Code != http.StatusOK || rec4.Header().Get("ETag") == tag3 {
		t.Fatalf("kid viewer matched owner ETag: status=%d tag=%q", rec4.Code, rec4.Header().Get("ETag"))
	}
}
