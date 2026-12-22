package mediafiles

import (
	"context"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func explainPlan(t *testing.T, s *database.Store, query string, args ...any) string {
	t.Helper()
	rows, err := s.Read().QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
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
	return strings.Join(lines, "\n")
}

func TestBriefTitleQueryPlans(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	cases := []struct {
		name      string
		query     string
		args      []any
		wantSub   []string
		forbidSub []string
	}{
		{
			name:      "TitlesByIDs",
			query:     "SELECT id FROM titles WHERE " + titlesByIDsWhere,
			args:      []any{"[1,2,3]"},
			wantSub:   []string{"USING INTEGER PRIMARY KEY"},
			forbidSub: []string{"SCAN titles"},
		},
		{
			name:      "TitlesByIDsWithKind",
			query:     "SELECT id FROM titles WHERE " + titlesByIDsKindWhere,
			args:      []any{"movie", "[1,2,3]"},
			wantSub:   []string{"USING INTEGER PRIMARY KEY"},
			forbidSub: []string{"SCAN titles"},
		},
		{
			name:      "RecentTitles",
			query:     "SELECT id FROM titles WHERE " + recentTitlesWhere,
			args:      []any{20},
			wantSub:   []string{"titles"},
			forbidSub: []string{"USE TEMP B-TREE FOR ORDER BY"},
		},
		{
			name:      "RecentTitlesWithKind",
			query:     "SELECT id FROM titles WHERE " + recentTitlesKindSQL,
			args:      []any{"movie", 20},
			wantSub:   []string{"titles_kind"},
			forbidSub: []string{"SCAN titles"},
		},
		{
			name:      "BriefMovieSlotsByIDs",
			query:     briefMovieSlotsByIDsSQL,
			args:      []any{"[1,2,3]"},
			wantSub:   []string{"items_title", "sqlite_autoindex_slots_1"},
			forbidSub: []string{"SCAN slots", "SCAN items"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := explainPlan(t, s, tc.query, tc.args...)
			t.Logf("%s plan:\n%s", tc.name, plan)
			for _, sub := range tc.wantSub {
				if !strings.Contains(plan, sub) {
					t.Errorf("%s plan missing %q:\n%s", tc.name, sub, plan)
				}
			}
			for _, bad := range tc.forbidSub {
				if strings.Contains(plan, bad) {
					t.Errorf("%s plan unexpectedly contains %q:\n%s", tc.name, bad, plan)
				}
			}
		})
	}
}
