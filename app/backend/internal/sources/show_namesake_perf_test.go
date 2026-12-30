package sources

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestOtherShowRefsUsesIndexAndMatchesFilter(t *testing.T) {
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "test.db"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	newTitle := func(kind, name, state string, aliases, tags []string, ids map[string]string) *mediafiles.Title {
		if aliases == nil {
			aliases = []string{}
		}
		if tags == nil {
			tags = []string{}
		}
		if ids == nil {
			ids = map[string]string{}
		}
		return &mediafiles.Title{
			Kind: kind, GateDriver: "none", Name: name, SortName: strings.ToLower(name),
			Aliases: aliases, Tags: tags, SourceIDs: ids, MetadataSource: "local",
			NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{},
			WhyAdded: "by_hand", Artwork: []string{}, Status: "released", State: state,
		}
	}

	var excludeID int64
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		for i := range 20 {
			m := newTitle("movie", fmt.Sprintf("Movie %d", i), "active", nil, nil, nil)
			if _, err := database.Insert(tx, "titles", m, domain.System); err != nil {
				return err
			}
		}
		for i := range 5 {
			a := newTitle("artist", fmt.Sprintf("Artist %d", i), "active", nil, nil, nil)
			if _, err := database.Insert(tx, "titles", a, domain.System); err != nil {
				return err
			}
		}
		for i := range 4 {
			sh := newTitle("show", fmt.Sprintf("Show %d", i), "active", []string{fmt.Sprintf("Alias %d", i)}, nil, nil)
			id, err := database.Insert(tx, "titles", sh, domain.System)
			if err != nil {
				return err
			}
			if i == 0 {
				excludeID = id
			}
		}
		rem := newTitle("show", "Removed Show", "removed", nil, nil, nil)
		_, err := database.Insert(tx, "titles", rem, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Verify EXPLAIN QUERY PLAN uses titles_kind index on production SQL predicate.
	rows, err := st.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN SELECT id FROM titles WHERE "+otherShowRefsWhere, excludeID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	if !strings.Contains(plan.String(), "INDEX titles_kind") {
		t.Fatalf("expected titles_kind index in plan, got:\n%s", plan.String())
	}

	sr := &Searcher{Store: st}
	got := sr.otherShowRefs(ctx, excludeID)
	var want []mediafiles.TitleRef
	for _, o := range sr.otherTitleRefs(ctx, excludeID) {
		if o.Kind == "show" {
			want = append(want, o)
		}
	}
	if len(got) != 3 || len(got) != len(want) {
		t.Fatalf("got %d shows, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i].ID != want[i].ID || got[i].Name != want[i].Name || len(got[i].Aliases) != len(want[i].Aliases) {
			t.Fatalf("mismatch at %d: got %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestFoundByOtherYearBatchParityAndQueryPlan(t *testing.T) {
	ctx := context.Background()
	st, err := database.Open(filepath.Join(t.TempDir(), "test.db"), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var src1, src2 int64
	badUTF8 := "Bad\xffName.2024.1080p"
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		src1, err = database.Insert(tx, "sources", &domain.Source{Name: "S1", Format: "torznab", URL: "https://s1.example", Protocol: "torrent", State: "enabled"}, domain.System)
		if err != nil {
			return err
		}
		src2, err = database.Insert(tx, "sources", &domain.Source{Name: "S2", Format: "torznab", URL: "https://s2.example", Protocol: "torrent", State: "enabled"}, domain.System)
		if err != nil {
			return err
		}
		for _, r := range []*domain.Release{
			{SourceID: src1, Name: "Film.2024.1080p", Protocol: "torrent", FoundBy: "auto_search", State: "judged", Parsed: map[string]any{otherYearKey: true}},
			{SourceID: src1, Name: "Plain.2024.1080p", Protocol: "torrent", FoundBy: "auto_search", State: "judged", Parsed: map[string]any{}},
			{SourceID: src1, Name: badUTF8, Protocol: "torrent", FoundBy: "auto_search", State: "judged", Parsed: map[string]any{otherYearKey: true}},
			{SourceID: src2, Name: "Other.2023.1080p", Protocol: "torrent", FoundBy: "auto_search", State: "judged", Parsed: map[string]any{otherYearKey: true}},
		} {
			if _, err := database.Insert(tx, "releases", r, domain.System); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := st.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+foundByOtherYearBatchSQL, src1, jsonText([]string{"Film.2024.1080p"}))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail)
		plan.WriteByte('\n')
	}
	if !strings.Contains(plan.String(), "USING INDEX releases_source_name") {
		t.Fatalf("expected releases_source_name index in plan, got:\n%s", plan.String())
	}

	all := []found{
		{src: domain.Source{ID: src1}, item: Item{Title: "Film.2024.1080p"}},
		{src: domain.Source{ID: src1}, item: Item{Title: "Plain.2024.1080p"}},
		{src: domain.Source{ID: src1}, item: Item{Title: badUTF8}},
		{src: domain.Source{ID: src2}, item: Item{Title: "Other.2023.1080p"}},
		{src: domain.Source{ID: src2}, item: Item{Title: "Film.2024.1080p"}}, // wrong source
		{src: domain.Source{ID: src1}, item: Item{Title: "Already.Marked", OtherYear: true}},
	}
	got := foundByOtherYearBatch(ctx, st.Read(), all)
	for _, f := range all {
		if f.item.OtherYear {
			continue
		}
		want := foundByOtherYear(ctx, st.Read(), f.src.ID, f.item.Title)
		if got[sourceNameKey{sourceID: f.src.ID, name: f.item.Title}] != want {
			t.Fatalf("parity mismatch for (%d, %q): got %v want %v", f.src.ID, f.item.Title, got[sourceNameKey{f.src.ID, f.item.Title}], want)
		}
	}
}

func TestTurnedDownNamesEmptySlice(t *testing.T) {
	got, err := turnedDownNames(context.Background(), nil, nil)
	if err != nil || got != nil {
		t.Fatalf("empty slotIDs: got (%v, %v), want (nil, nil)", got, err)
	}
}

func BenchmarkOtherShowRefsVsAll(b *testing.B) {
	ctx := context.Background()
	st, err := database.Open(filepath.Join(b.TempDir(), "bench.db"), database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		for i := range 2000 {
			m := &mediafiles.Title{Kind: "movie", GateDriver: "none", Name: fmt.Sprintf("Movie %d", i), SortName: fmt.Sprintf("movie %d", i), State: "active", Aliases: []string{"Alt"}, Tags: []string{"tag"}, SourceIDs: map[string]string{"tmdb": fmt.Sprintf("%d", i+1)}, MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, Status: "released"}
			if _, err := database.Insert(tx, "titles", m, domain.System); err != nil {
				return err
			}
		}
		for i := range 100 {
			sh := &mediafiles.Title{Kind: "show", GateDriver: "none", Name: fmt.Sprintf("Show %d", i), SortName: fmt.Sprintf("show %d", i), State: "active", Aliases: []string{"Alt"}, Tags: []string{"tag"}, SourceIDs: map[string]string{"tmdb": fmt.Sprintf("%d", i+10000)}, MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, Status: "running"}
			if _, err := database.Insert(tx, "titles", sh, domain.System); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	sr := &Searcher{Store: st}
	b.Run("all_titles_filtered", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var shows []mediafiles.TitleRef
			for _, o := range sr.otherTitleRefs(ctx, 0) {
				if o.Kind == "show" {
					shows = append(shows, o)
				}
			}
			if len(shows) != 100 {
				b.Fatalf("got %d", len(shows))
			}
		}
	})
	b.Run("otherShowRefs_indexed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			shows := sr.otherShowRefs(ctx, 0)
			if len(shows) != 100 {
				b.Fatalf("got %d", len(shows))
			}
		}
	})
}
