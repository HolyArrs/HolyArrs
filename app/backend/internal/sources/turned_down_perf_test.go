package sources

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func explainDetails(t *testing.T, db database.Lister, query string, args ...any) string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain %q: %v", query, err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, " | ")
}

func TestTurnedDownListUsesPartialIndex(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/feed")
	where, args, order := listReleasesQuery("turned_down")

	countPlan := explainDetails(t, f.s.Read(), "SELECT count(*) FROM releases WHERE "+where, args...)
	if !strings.Contains(countPlan, "releases_turned_down") {
		t.Fatalf("expected turned-down count to use releases_turned_down, got: %s", countPlan)
	}

	pagePlan := explainDetails(t, f.s.Read(),
		"SELECT id FROM releases WHERE "+where+" ORDER BY "+order+" LIMIT ? OFFSET ?",
		append(args, 50, 0)...,
	)
	if !strings.Contains(pagePlan, "releases_turned_down") {
		t.Fatalf("expected turned-down page to use releases_turned_down, got: %s", pagePlan)
	}
	if strings.Contains(pagePlan, "USE TEMP B-TREE FOR ORDER BY") {
		t.Fatalf("expected turned-down page to avoid temp B-tree sort, got: %s", pagePlan)
	}
}

type countCatalog struct {
	rigCatalog
	epCalls    int
	albumCalls int
}

func (c *countCatalog) EpisodeLabels(_ context.Context, ids []int64) string {
	c.epCalls++
	if len(ids) == 0 {
		return ""
	}
	return "S01E01"
}

func (c *countCatalog) AlbumLabels(_ context.Context, ids []int64) string {
	c.albumCalls++
	if len(ids) == 0 {
		return ""
	}
	return "Album"
}

func TestHandlersNamedSkipsIrrelevantLabelsAndBatches(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/feed")
	ctx := context.Background()
	cat := &countCatalog{}
	h := &Handlers{Store: f.s, Catalog: cat}

	slotID := f.slotID
	sn, err := mediafiles.SlotNamesBatch(ctx, f.s.Read(), []int64{slotID})
	if err != nil {
		t.Fatal(err)
	}
	if sn[slotID].Kind != "movie" {
		t.Fatalf("expected seeded slot kind movie, got %q", sn[slotID].Kind)
	}

	vs := []ReleaseView{{
		SourceID: f.srcID,
		SlotID:   &slotID,
		SlotIDs:  []int64{slotID},
	}}
	h.named(ctx, vs)

	if vs[0].SourceName == "" || vs[0].TitleID == nil || vs[0].TitleName == "" {
		t.Fatalf("expected SourceName/TitleID/TitleName to be filled: %+v", vs[0])
	}
	if cat.epCalls != 0 || cat.albumCalls != 0 {
		t.Fatalf("expected movie release to skip EpisodeLabels and AlbumLabels, got ep=%d album=%d", cat.epCalls, cat.albumCalls)
	}
}

// esNames keeps a Spanish name for every title.
type esNames struct{ *metadata.Static }

func (esNames) KeptText(_ context.Context, _, _, lang string) (metadata.TitleText, bool) {
	return metadata.TitleText{Name: "Título"}, lang == "es"
}

// The Held and Turned down lists name titles in the page's language (#2053).
func TestListedReleasesInPageLanguage(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/feed")
	ctx := context.Background()
	if err := f.s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE titles SET source_ids = '{"tmdb":"101"}'`); err != nil {
			return err
		}
		_, err := database.Insert(tx, "releases", &domain.Release{SourceID: f.srcID, Name: "Dune.1080p-G", LinkRef: "x", Protocol: "torrent", Flags: []string{},
			Parsed: map[string]any{}, MatchedSlotIDs: []int64{f.slotID}, Verdict: map[string]any{}, FoundBy: "feed", State: "turned_down"}, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h := &Handlers{Store: f.s, Catalog: rigCatalog{}, Metadata: esNames{metadata.Lab()}, Search: func() *Searcher { return &Searcher{Store: f.s} }}
	for lang, want := range map[string]string{"es": `"title_name":"Título"`, "en": `"title_name":"Dune`} {
		r := httptest.NewRequest("GET", "/api/v1/turned-down", nil)
		r.Header.Set("X-HolyArrs-Language", lang)
		w := httptest.NewRecorder()
		h.listState("turned_down")(w, r)
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s: %s", lang, w.Body.String())
		}
	}
}

func TestTurnedDownNamesUsesPartialIndex(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/feed")

	singlePlan := explainDetails(t, f.s.Read(), turnedDownNamesSQL, f.slotID, f.slotID)
	if !strings.Contains(singlePlan, "releases_turned_down") {
		t.Fatalf("expected turnedDownNamesSQL to use releases_turned_down, got: %s", singlePlan)
	}
	if !strings.Contains(singlePlan, "SCAN releases USING INDEX releases_turned_down") {
		t.Fatalf("expected turnedDownNamesSQL to scan via releases_turned_down, got: %s", singlePlan)
	}

	batchPlan := explainDetails(t, f.s.Read(), turnedDownNamesBatchSQL, jsonText([]int64{f.slotID, f.slotID + 1}))
	if !strings.Contains(batchPlan, "releases_turned_down") {
		t.Fatalf("expected turnedDownNamesBatchSQL to use releases_turned_down, got: %s", batchPlan)
	}
	if !strings.Contains(batchPlan, "SCAN r USING INDEX releases_turned_down") {
		t.Fatalf("expected turnedDownNamesBatchSQL to scan via releases_turned_down, got: %s", batchPlan)
	}
}

func TestTurnedDownNamesForSlotsParity(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/feed")
	ctx := context.Background()
	s1 := f.slotID
	s2 := f.slotID + 100
	s3 := f.slotID + 200
	s4 := f.slotID + 300

	insert := func(name, hash, protocol, state string, matched []int64, verdict map[string]any) {
		t.Helper()
		if err := f.s.Write(ctx, func(tx *sql.Tx) error {
			var h *string
			if hash != "" {
				h = &hash
			}
			_, err := database.Insert(tx, "releases", &domain.Release{
				SourceID: f.srcID, Name: name, InfoHash: h, LinkRef: "x", Protocol: protocol,
				Flags: []string{}, Parsed: map[string]any{}, MatchedSlotIDs: matched, Verdict: verdict,
				FoundBy: "feed", State: state,
			}, domain.System)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Whole release turned down (uses matched_slot_ids)
	insert("Whole.1080p-GRP", "h1", "torrent", "turned_down", []int64{s1, s2, s1}, map[string]any{})
	// Per-slot turned down while release itself is not in state='turned_down'
	insert("PerSlot.1080p-GRP", "h2", "torrent", "judged", []int64{s1, s2, s3}, map[string]any{"turned_down_slot_ids": []int64{s2}})
	// state='turned_down' narrowed to turned_down_slot_ids (must NOT apply to s1)
	insert("Narrow.1080p-GRP", "h3", "usenet", "turned_down", []int64{s1, s3}, map[string]any{"turned_down_slot_ids": []int64{s3}})
	// Failed download scoped to protocol
	insert("FailProto.1080p-GRP", "h4", "usenet", "turned_down", []int64{s1}, map[string]any{"turned_down_reason": "the download failed: connection reset"})
	// Failed download with refused content (cross-protocol)
	insert("FailFake.1080p-GRP", "h5", "usenet", "turned_down", []int64{s2}, map[string]any{"turned_down_reason": "the download failed: fake files"})
	// Unrelated judged release (must be ignored)
	insert("Active.1080p-GRP", "h6", "torrent", "judged", []int64{s1, s2, s3, s4}, map[string]any{})

	empty, err := turnedDownNamesForSlots(ctx, f.s.Read(), nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty slotIDs = %v, %v", empty, err)
	}

	batch, err := turnedDownNamesForSlots(ctx, f.s.Read(), []int64{s1, s2, s3, s4})
	if err != nil {
		t.Fatalf("turnedDownNamesForSlots: %v", err)
	}
	for _, id := range []int64{s1, s2, s3, s4} {
		want, err := turnedDownNames(ctx, f.s.Read(), id)
		if err != nil {
			t.Fatalf("turnedDownNames(%d): %v", id, err)
		}
		got := slices.Clone(batch[id])
		slices.Sort(want)
		slices.Sort(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("slot %d mismatch:\n got=%v\nwant=%v", id, got, want)
		}
	}
}
