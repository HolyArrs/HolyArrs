package sources

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func seedStranded(t *testing.T) fixture {
	t.Helper()
	lf := &liveFeed{}
	lf.set(duneFeed)
	return seed(t, lf.url(t))
}

// A title no Source would be asked for is counted for Settings: every Source
// has tags and the title shares none. A tag on the title, on its Pick rules,
// or a Source with no tags takes it off the count.
func TestStranded(t *testing.T) {
	f := seedStranded(t)
	ctx := context.Background()
	count := func(want int) string {
		t.Helper()
		n, text, err := Stranded(ctx, f.s)
		if err != nil || n != want {
			t.Fatalf("stranded %d (%q, %v), want %d", n, text, err, want)
		}
		return text
	}

	count(0) // an untagged Source serves every title
	exec(t, f, `UPDATE sources SET tags = '["toloka"]'`)
	if text := count(1); !strings.HasPrefix(text, "1 title has no Source") {
		t.Fatalf("text %q", text)
	}
	exec(t, f, `UPDATE titles SET tags = '["toloka"]'`)
	count(0)
	exec(t, f, `UPDATE titles SET tags = '[]'`)
	exec(t, f, `UPDATE pick_rules SET body = json_set(body, '$.tags', json('["toloka"]'))`)
	count(0)

	// Pick rules with a tag no Source has leave every Source out.
	exec(t, f, `UPDATE pick_rules SET body = json_set(body, '$.tags', json('["hd"]'))`)
	count(1)

	// A title not kept up to date is never searched on its own, and with no
	// Source that searches on its own there is nothing to say here.
	exec(t, f, `UPDATE titles SET keep_up_to_date = 0`)
	count(0)
	exec(t, f, `UPDATE titles SET keep_up_to_date = 1`)
	exec(t, f, `UPDATE sources SET state = 'disabled'`)
	count(0)
}

type countingLister struct {
	inner   database.Lister
	queries []string
}

func (c *countingLister) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	c.queries = append(c.queries, query)
	return c.inner.QueryContext(ctx, query, args...)
}

func TestStrandedEarlyExitWhenNoAutoSearch(t *testing.T) {
	f := seedStranded(t)
	exec(t, f, `UPDATE sources SET state = 'disabled'`)
	srcs, err := database.Select[domain.Source](context.Background(), f.s.Read(), "sources", anyState)
	if err != nil {
		t.Fatal(err)
	}
	cl := &countingLister{inner: f.s.Read()}
	n, text, err := strandedFrom(context.Background(), cl, srcs)
	if err != nil || n != 0 || text != "" {
		t.Fatalf("got %d, %q, %v; want 0, \"\", nil", n, text, err)
	}
	if len(cl.queries) != 0 {
		t.Fatalf("expected 0 queries when no Source auto-searches, got %d: %v", len(cl.queries), cl.queries)
	}
	// A non-anyState Source (e.g. removed) passed by callers loading all rows is ignored.
	removed := domain.Source{State: "removed", Format: "torznab", Kinds: []string{"movie"}, UseFor: domain.SourceUse{AutoSearch: true}}
	if n, text, err := StrandedWithSources(context.Background(), f.s, append(srcs, removed)); err != nil || n != 0 || text != "" {
		t.Fatalf("StrandedWithSources got %d, %q, %v; want 0, \"\", nil", n, text, err)
	}
}

func TestStrandedEdgeCasesAndKindFilter(t *testing.T) {
	f := seedStranded(t)
	ctx := context.Background()

	// Add a kept-up-to-date show while the tagged source only auto-searches
	// movies; the show must be ignored.
	exec(t, f, `UPDATE sources SET tags = '["toloka"]', kinds = '["movie"]'`)
	exec(t, f, `INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, year, aliases, source_ids, metadata_source,
		keep_up_to_date, new_parts_policy, release_gate, gate_delay_days, why_added, status, state, gate_driver, music_types, artwork, tags)
		SELECT created_at, created_by, updated_at, updated_by, 'show', 'Show One', 'show one', 2024, '[]', '{}', metadata_source,
		1, new_parts_policy, release_gate, gate_delay_days, why_added, status, 'active', gate_driver, music_types, artwork, '[]' FROM titles LIMIT 1`)
	exec(t, f, `INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, keep_up_to_date, is_main)
		SELECT created_at, created_by, updated_at, updated_by, (SELECT id FROM titles WHERE kind = 'show'), label, pick_rules_id, library_folder_id, folder_name, 1, is_main FROM versions LIMIT 1`)

	n, text, err := Stranded(ctx, f.s)
	if err != nil || n != 1 || !strings.HasPrefix(text, "1 title has no Source") {
		t.Fatalf("got %d (%q, %v), want 1", n, text, err)
	}

	exec(t, f, `UPDATE pick_rules SET body = '{}'`)
	exec(t, f, `UPDATE titles SET tags = '["toloka"]' WHERE kind = 'movie'`)
	if n, _, err := Stranded(ctx, f.s); err != nil || n != 0 {
		t.Fatalf("got %d (%v), want 0", n, err)
	}
}

func TestStrandedProjectedMatchesFullReaders(t *testing.T) {
	f := seedStranded(t)
	ctx := context.Background()
	db := f.s.Read()

	exec(t, f, `INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, name, sort_name, year, aliases, source_ids, metadata_source,
		keep_up_to_date, new_parts_policy, release_gate, gate_delay_days, why_added, status, state, gate_driver, music_types, artwork, tags)
		SELECT created_at, created_by, updated_at, updated_by, 'show', 'Show Tags', 'show tags', 2024, '[]', '{}', metadata_source,
		1, new_parts_policy, release_gate, gate_delay_days, why_added, status, 'active', gate_driver, music_types, artwork, '["toloka","hd"]' FROM titles LIMIT 1`)
	exec(t, f, `INSERT INTO pick_rules (created_at, created_by, updated_at, updated_by, name, kinds, revision, preset, body)
		SELECT created_at, created_by, updated_at, updated_by, 'Empty', kinds, revision, preset, '{}' FROM pick_rules LIMIT 1`)
	exec(t, f, `INSERT INTO pick_rules (created_at, created_by, updated_at, updated_by, name, kinds, revision, preset, body)
		SELECT created_at, created_by, updated_at, updated_by, 'Tagged', kinds, revision, preset, '{"tags":["toloka"]}' FROM pick_rules LIMIT 1`)

	fullTitles, err := database.Select[mediafiles.Title](ctx, db, "titles", strandedTitlesWhere, `["movie","show"]`)
	if err != nil {
		t.Fatal(err)
	}
	slimTitles, err := database.Select[strandedTitle](ctx, db, "titles", strandedTitlesWhere, `["movie","show"]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(slimTitles) != len(fullTitles) {
		t.Fatalf("titles len %d != %d", len(slimTitles), len(fullTitles))
	}
	for i := range fullTitles {
		if slimTitles[i].ID != fullTitles[i].ID || slimTitles[i].Kind != fullTitles[i].Kind || !slices.Equal(slimTitles[i].Tags, fullTitles[i].Tags) {
			t.Fatalf("title[%d] mismatch: slim=%+v full=(%d,%s,%v)", i, slimTitles[i], fullTitles[i].ID, fullTitles[i].Kind, fullTitles[i].Tags)
		}
	}

	fullVersions, err := database.Select[mediafiles.Version](ctx, db, "versions", "keep_up_to_date = 1")
	if err != nil {
		t.Fatal(err)
	}
	slimVersions, err := database.Select[strandedVersion](ctx, db, "versions", "keep_up_to_date = 1")
	if err != nil {
		t.Fatal(err)
	}
	if len(slimVersions) != len(fullVersions) {
		t.Fatalf("versions len %d != %d", len(slimVersions), len(fullVersions))
	}
	for i := range fullVersions {
		if slimVersions[i].ID != fullVersions[i].ID || slimVersions[i].TitleID != fullVersions[i].TitleID || slimVersions[i].PickRulesID != fullVersions[i].PickRulesID {
			t.Fatalf("version[%d] mismatch: slim=%+v full=(%d,%d,%d)", i, slimVersions[i], fullVersions[i].ID, fullVersions[i].TitleID, fullVersions[i].PickRulesID)
		}
	}

	fullRules, err := database.Select[mediafiles.PickRules](ctx, db, "pick_rules", "1=1")
	if err != nil {
		t.Fatal(err)
	}
	slimRules, err := database.Select[strandedRule](ctx, db, "pick_rules", "1=1")
	if err != nil {
		t.Fatal(err)
	}
	if len(slimRules) != len(fullRules) {
		t.Fatalf("rules len %d != %d", len(slimRules), len(fullRules))
	}
	for i := range fullRules {
		if slimRules[i].ID != fullRules[i].ID || !slices.Equal(slimRules[i].Body.Tags, fullRules[i].Body.Tags) {
			t.Fatalf("rule[%d] mismatch: slim=%+v full=(%d,%v)", i, slimRules[i], fullRules[i].ID, fullRules[i].Body.Tags)
		}
	}
}

func TestStrandedTitleQueryUsesKindIndex(t *testing.T) {
	f := seedStranded(t)
	cols := database.SelectList(&strandedTitle{})
	for _, kindsArg := range []string{`["movie"]`, `["movie","show","artist"]`} {
		rows, err := f.s.Read().QueryContext(context.Background(), "EXPLAIN QUERY PLAN SELECT "+cols+" FROM titles WHERE "+strandedTitlesWhere, kindsArg)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		joined := strings.Join(plan, "\n")
		if !strings.Contains(joined, "titles_kind") {
			t.Fatalf("kinds=%s: expected titles_kind index in query plan, got:\n%s", kindsArg, joined)
		}
	}
}
