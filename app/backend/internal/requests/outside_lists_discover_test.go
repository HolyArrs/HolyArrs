package requests

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestParseDiscoverRule(t *testing.T) {
	rule, norm, err := ParseDiscoverRule(`{"watch_region":"ca","watch_providers":[8,337,8],"monetization":["Flatrate","flatrate"],"language":"EN","genres":[878,14,0],"without_genres":[27],"min_rating":7.5,"min_votes":200,"last_days":90,"sort":"rating"}`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rule.WatchRegion != "CA" || rule.Language != "en" || rule.MaxItems != defaultDiscoverMaxItems || rule.Sort != "rating" {
		t.Fatalf("unexpected normalized rule: %+v", rule)
	}
	if len(rule.WatchProviders) != 2 || rule.WatchProviders[0] != 8 || rule.WatchProviders[1] != 337 {
		t.Fatalf("unexpected providers: %v", rule.WatchProviders)
	}
	if len(rule.Monetization) != 1 || rule.Monetization[0] != "flatrate" {
		t.Fatalf("unexpected monetization: %v", rule.Monetization)
	}
	if len(rule.Genres) != 2 || rule.Genres[0] != 14 || rule.Genres[1] != 878 {
		t.Fatalf("unexpected genres: %v", rule.Genres)
	}
	if norm == "" {
		t.Fatal("expected normalized json")
	}

	for _, bad := range []string{
		`{"watch_region":"USA"}`,
		`{"language":"eng"}`,
		`{"monetization":["cable"]}`,
		`{"min_rating":11}`,
		`{"min_votes":-1}`,
		`{"sort":"alphabetical"}`,
		`{"max_items":101}`,
		`{"unknown_field":1}`,
	} {
		if _, _, err := ParseDiscoverRule(bad); err == nil {
			t.Errorf("expected error for %s", bad)
		}
	}
}

func TestBuildDiscoverQuery(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	rule := DiscoverRule{
		WatchProviders: []int{8, 9},
		Monetization:   []string{"flatrate"},
		Language:       "en",
		Genres:         []int{14, 878},
		WithoutGenres:  []int{27},
		MinRating:      7.5,
		MinVotes:       200,
		LastDays:       90,
		Sort:           "newest",
		MaxItems:       20,
	}
	mq := BuildDiscoverQuery(rule, "movie", now)
	if mq.Get("sort_by") != "primary_release_date.desc" {
		t.Fatalf("movie sort_by = %q", mq.Get("sort_by"))
	}
	if mq.Get("watch_region") != "US" {
		t.Fatalf("default watch_region = %q", mq.Get("watch_region"))
	}
	if mq.Get("with_watch_providers") != "8|9" || mq.Get("with_genres") != "14,878" || mq.Get("without_genres") != "27" {
		t.Fatalf("unexpected filter params: %v", mq)
	}
	if mq.Get("primary_release_date.gte") != "2026-03-17" || mq.Get("primary_release_date.lte") != "2026-06-15" {
		t.Fatalf("unexpected movie date window: %v", mq)
	}

	rule.IncludeUpcoming = true
	sq := BuildDiscoverQuery(rule, "show", now)
	if sq.Get("sort_by") != "first_air_date.desc" {
		t.Fatalf("show sort_by = %q", sq.Get("sort_by"))
	}
	if sq.Get("first_air_date.gte") != "2026-03-17" || sq.Get("first_air_date.lte") != "" {
		t.Fatalf("unexpected show date window: %v", sq)
	}
}

func TestFetchTMDBDiscoverCapsMaxItems(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		results := make([]map[string]any, 0, 20)
		for i := 1; i <= 20; i++ {
			id := (page-1)*20 + i
			results = append(results, map[string]any{
				"id":           id,
				"title":        "Movie " + strconv.Itoa(id),
				"release_date": "2026-05-01",
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total_pages": 10, "results": results})
	}))
	defer srv.Close()

	s := &OutsideLists{
		TMDBBase:  srv.URL,
		TMDBToken: func(context.Context) (string, error) { return "tok", nil },
		HTTP:      srv.Client(),
		Now:       func() time.Time { return time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC) },
	}
	es, err := s.fetchTMDBDiscover(context.Background(), `{"max_items":25}`, "movie")
	if err != nil {
		t.Fatalf("fetchTMDBDiscover: %v", err)
	}
	if len(es) != 25 || calls != 2 {
		t.Fatalf("got %d entries in %d calls; want 25 in 2", len(es), calls)
	}
	if es[0].tmdb != "1" || es[24].tmdb != "25" {
		t.Fatalf("unexpected ids: first=%s last=%s", es[0].tmdb, es[24].tmdb)
	}
}

func TestDiscoverListDefaultsAndPreview(t *testing.T) {
	ctx := context.Background()
	st, err := database.Open(t.TempDir()+"/test.db", database.Options{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()
	owner := domain.Actor{Kind: "system", ID: 1}
	var folderID int64
	err = st.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO library_folders (created_at, created_by, updated_at, updated_by, label, kind, path) VALUES ('2026-01-01T00:00:00Z','{"kind":"system","id":1}','2026-01-01T00:00:00Z','{"kind":"system","id":1}','Movies','movie','/movies')`)
		if err != nil {
			return err
		}
		folderID, err = res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, state, name, sort_name, source_ids, metadata_source, why_added, keep_up_to_date) VALUES ('2026-01-01T00:00:00Z','{"kind":"system","id":1}','2026-01-01T00:00:00Z','{"kind":"system","id":1}','movie','active','Existing','existing','{"tmdb":"101"}','tmdb','by_hand',1)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO never_add (created_at, created_by, updated_at, updated_by, kind, source_ids, name) VALUES ('2026-01-01T00:00:00Z','{"kind":"system","id":1}','2026-01-01T00:00:00Z','{"kind":"system","id":1}','movie','{"tmdb":"102"}','Blocked')`); err != nil {
			return err
		}
		uRes, err := tx.Exec(`INSERT INTO users (created_at, created_by, updated_at, updated_by, name, role, state, password_hash) VALUES ('2026-01-01T00:00:00Z','{"kind":"system","id":1}','2026-01-01T00:00:00Z','{"kind":"system","id":1}','Owner','owner','active','x')`)
		if err != nil {
			return err
		}
		userID, err := uRes.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO asks (created_at, created_by, updated_at, updated_by, kind, tmdb_id, name, state, source_ids, asked_by, asked_at) VALUES ('2026-01-01T00:00:00Z','{"kind":"system","id":1}','2026-01-01T00:00:00Z','{"kind":"system","id":1}','movie','103','Requested','asked','{"tmdb":"103"}',?,'2026-01-01T00:00:00Z')`, userID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed db: %v", err)
	}

	l, err := AddOutsideList(ctx, st, OutsideListInput{
		Name:            "Top Sci-Fi",
		Kind:            ListTMDBDiscover,
		TitleKind:       "movie",
		Ref:             `{"genres":[878],"min_rating":7}`,
		LibraryFolderID: folderID,
	}, owner)
	if err != nil {
		t.Fatalf("AddOutsideList: %v", err)
	}
	if !l.MakeRequests {
		t.Fatal("expected tmdb_discover to default make_requests to true")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_pages": 1,
			"results": []map[string]any{
				{"id": 101, "title": "Existing", "release_date": "2026-01-01"},
				{"id": 102, "title": "Blocked", "release_date": "2026-01-02"},
				{"id": 103, "title": "Requested", "release_date": "2026-01-03"},
				{"id": 104, "title": "New Pick", "release_date": "2026-01-04"},
			},
		})
	}))
	defer srv.Close()

	svc := &OutsideLists{
		Store:     st,
		TMDBBase:  srv.URL,
		TMDBToken: func(context.Context) (string, error) { return "tok", nil },
		HTTP:      srv.Client(),
	}
	items, err := svc.previewDiscoverItems(ctx, `{"genres":[878]}`, "movie")
	if err != nil {
		t.Fatalf("previewDiscoverItems: %v", err)
	}
	if len(items) != 4 {
		t.Fatalf("got %d preview items, want 4", len(items))
	}
	want := []string{"already", "never_add", "requested", "would_add"}
	for i, w := range want {
		if items[i].Status != w {
			t.Errorf("item %d (%s) status = %q, want %q", i, items[i].TMDBID, items[i].Status, w)
		}
	}
}
