package discover

import (
	"context"
	"database/sql"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/requests"
	engine "github.com/HolyArrs/holyarrs/app/backend/internal/suggest"
)

func seedExploreJoinFixture(t testing.TB, s *database.Store, movies, shows int) (items []metadata.DiscoverItem, showIDs []int64, cardID int64) {
	t.Helper()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	past := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	future := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO media_servers(id, created_at, created_by, updated_at, updated_by, name, kind, url) VALUES (1, 'a', '{}', 'a', '{}', 'Plex', 'plex', 'http://p')`); err != nil {
			return err
		}
		for i := range movies {
			tmdb := fmt.Sprintf("%d", 1000+i)
			rel := past
			title := mediafiles.Title{
				Kind: "movie", Name: fmt.Sprintf("Movie %d", i), SortName: fmt.Sprintf("movie %d", i),
				State: "active", Status: "released", MetadataSource: "tmdb",
				NewPartsPolicy: "all", ReleaseGate: "released", WhyAdded: "by_hand", GateDriver: "none",
				SourceIDs: map[string]string{"tmdb": tmdb}, DigitalDate: &rel,
			}
			if _, err := database.Insert(tx, "titles", &title, domain.System); err != nil {
				return err
			}
			if i == 0 {
				cardID = title.ID
			}
			if i == 1 {
				if _, err := tx.Exec(`INSERT INTO never_add(created_at, created_by, updated_at, updated_by, kind, name, source_ids) VALUES ('a', '{}', 'a', '{}', 'movie', 'Blocked', '{"tmdb":"9999"}')`); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(`INSERT INTO media_server_owned(media_server_id, kind, ref, item, read_at) VALUES (1, 'movie', ?, '1', 'a')`, "tmdb:"+tmdb); err != nil {
				return err
			}
			items = append(items, metadata.DiscoverItem{Kind: "movie", TMDBID: tmdb, Name: title.Name, Released: "2026-11-01"})
		}
		for i := range shows {
			tmdb := fmt.Sprintf("%d", 5000+i)
			title := mediafiles.Title{
				Kind: "show", Name: fmt.Sprintf("Show %d", i), SortName: fmt.Sprintf("show %d", i),
				State: "active", Status: "running", MetadataSource: "tmdb",
				NewPartsPolicy: "all", ReleaseGate: "released", WhyAdded: "by_hand", GateDriver: "none",
				SourceIDs: map[string]string{"tmdb": tmdb},
			}
			if _, err := database.Insert(tx, "titles", &title, domain.System); err != nil {
				return err
			}
			showIDs = append(showIDs, title.ID)
			s1, s2 := 1, 2
			p1 := mediafiles.Part{TitleID: title.ID, Kind: "season", Number: &s1, Name: "Season 1", ReleaseDate: &past, Included: true}
			p2 := mediafiles.Part{TitleID: title.ID, Kind: "season", Number: &s2, Name: "Season 2", ReleaseDate: &future, Included: true}
			if _, err := database.Insert(tx, "parts", &p1, domain.System); err != nil {
				return err
			}
			if _, err := database.Insert(tx, "parts", &p2, domain.System); err != nil {
				return err
			}
			epName := "Pilot"
			ep := mediafiles.Item{TitleID: title.ID, PartID: &p1.ID, Kind: "episode", Name: &epName, AirDate: &past}
			if _, err := database.Insert(tx, "items", &ep, domain.System); err != nil {
				return err
			}
			items = append(items, metadata.DiscoverItem{Kind: "show", TMDBID: tmdb, Name: title.Name, Released: "2026-11-01"})
		}
		_ = now
		// Add out-of-library items + blocked item + library card.
		items = append(items,
			metadata.DiscoverItem{Kind: "movie", TMDBID: "9999", Name: "Blocked"},
			metadata.DiscoverItem{Kind: "movie", TMDBID: "8888", Name: "Not In Library"},
			metadata.DiscoverItem{Kind: "show", TMDBID: "7777", Name: "Show Not In Library"},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return items, showIDs, cardID
}

func TestExploreJoinBatchMatchesUnbatchedAndPlans(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	items, _, cardID := seedExploreJoinFixture(t, s, 4, 3)
	items = append(items, metadata.DiscoverItem{Kind: "movie", TMDBID: fmt.Sprintf("library:%d", cardID), Name: "Lib Card"})
	items = append(items, metadata.DiscoverItem{Kind: "movie", TMDBID: "library:999999", Name: "Gone Card"})

	h := testHandlers(s, &metadata.Static{})
	h.CardFresh = func(ctx context.Context, it metadata.DiscoverItem, titleID int64) (*engine.Fresh, error) {
		return CardFresh(ctx, s, now, it, titleID)
	}
	h.OpenAsk = func(ctx context.Context, tmdbID string, me int64) (*requests.AskBrief, error) {
		return requests.OpenMovieAsk(ctx, s.Read(), tmdbID, me, false)
	}
	h.OpenShowAsk = func(ctx context.Context, ids map[string]string, me int64) (*requests.AskBrief, error) {
		return requests.OpenShowAsk(ctx, s.Read(), ids, me)
	}

	bCtx, err := WithJoinBatch(ctx, s.Read(), items, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		wantV, wantNever, err := h.LibraryJoin(ctx, it, 1)
		if err != nil {
			t.Fatal(err)
		}
		gotV, gotNever, err := h.LibraryJoin(bCtx, it, 1)
		if err != nil {
			t.Fatal(err)
		}
		if gotNever != wantNever || !reflect.DeepEqual(gotV, wantV) {
			t.Errorf("item %s:%s:\n  got=(%+v, never=%v)\n  want=(%+v, never=%v)", it.Kind, it.TMDBID, gotV, gotNever, wantV, wantNever)
		}
	}

	// Verify ExploreViews runs cleanly across multiple rows.
	var eItems []engine.Item
	for _, it := range items[:6] {
		eItems = append(eItems, engine.Item{Kind: it.Kind, TMDBID: it.TMDBID, Name: it.Name, Released: it.Released})
	}
	req := httptest.NewRequest("GET", "/api/v1/explore/head", nil)
	views, err := h.ExploreViews(ctx, req, []engine.Row{{ID: "r1", Type: "np_rail", Title: "Row 1", Items: eItems}})
	if err != nil || len(views) != 1 || len(views[0].Items) == 0 {
		t.Fatalf("ExploreViews: len=%d err=%v", len(views), err)
	}

	// Verify EXPLAIN QUERY PLAN uses indexes.
	plan := func(sqlText string, args ...any) string {
		t.Helper()
		rows, err := s.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+sqlText, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var sb strings.Builder
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			sb.WriteString(detail)
			sb.WriteByte('\n')
		}
		return sb.String()
	}
	pt := plan(joinTitlesByTMDBSQL, `["1000","5000"]`)
	if !strings.Contains(pt, "titles_tmdb") {
		t.Errorf("joinTitlesByTMDBSQL plan missing titles_tmdb:\n%s", pt)
	}
	pl := plan(freshShowLastAirSQL, `[1,2]`, "2026-12-30")
	if !strings.Contains(pl, "items_title") {
		t.Errorf("freshShowLastAirSQL plan missing items_title:\n%s", pl)
	}
	ps := plan(freshShowSeasonsSQL, `[1,2]`)
	if !strings.Contains(ps, "parts_season") {
		t.Errorf("freshShowSeasonsSQL plan missing parts_season:\n%s", ps)
	}
}

func BenchmarkExploreViews(b *testing.B) {
	s, err := database.Open(b.TempDir(), database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	items, _, _ := seedExploreJoinFixture(b, s, 40, 20)
	h := testHandlers(s, &metadata.Static{})
	h.CardFresh = func(ctx context.Context, it metadata.DiscoverItem, titleID int64) (*engine.Fresh, error) {
		return CardFresh(ctx, s, now, it, titleID)
	}
	h.OpenAsk = func(ctx context.Context, tmdbID string, me int64) (*requests.AskBrief, error) {
		return requests.OpenMovieAsk(ctx, s.Read(), tmdbID, me, false)
	}
	h.OpenShowAsk = func(ctx context.Context, ids map[string]string, me int64) (*requests.AskBrief, error) {
		return requests.OpenShowAsk(ctx, s.Read(), ids, me)
	}
	b.Run("PerItem", func(b *testing.B) {
		for range b.N {
			for _, it := range items {
				if _, _, err := h.LibraryJoin(ctx, it, 1); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("Batched", func(b *testing.B) {
		for range b.N {
			bCtx, err := WithJoinBatch(ctx, s.Read(), items, 1, now)
			if err != nil {
				b.Fatal(err)
			}
			for _, it := range items {
				if _, _, err := h.LibraryJoin(bCtx, it, 1); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
