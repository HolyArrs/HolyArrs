package subtitles

import (
	"context"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func explainStale(t *testing.T, db database.Lister, query string, args ...any) string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain %q: %v", query, err)
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(parts, " | ")
}

func TestStaleFilesQueryPlans(t *testing.T) {
	b := subPinSeed(t)
	db := b.f.st.Read()

	unlookedPlan := explainStale(t, db, staleUnlookedSQL, 0, 100)
	for _, want := range []string{"subtitle_looks_file", "slots_file"} {
		if !strings.Contains(unlookedPlan, want) {
			t.Fatalf("expected staleUnlookedSQL to use %s, got: %s", want, unlookedPlan)
		}
	}
	for _, bad := range []string{"SCAN s", "USE TEMP B-TREE"} {
		if strings.Contains(unlookedPlan, bad) {
			t.Fatalf("expected staleUnlookedSQL to avoid %q, got: %s", bad, unlookedPlan)
		}
	}

	lookedPlan := explainStale(t, db, staleLookedSQL)
	for _, want := range []string{"SCAN l", "slots_file"} {
		if !strings.Contains(lookedPlan, want) {
			t.Fatalf("expected staleLookedSQL to use %s, got: %s", want, lookedPlan)
		}
	}
	for _, bad := range []string{"SCAN s", "USE TEMP B-TREE FOR DISTINCT"} {
		if strings.Contains(lookedPlan, bad) {
			t.Fatalf("expected staleLookedSQL to avoid %q, got: %s", bad, lookedPlan)
		}
	}
}

func TestStaleFilesTwoPassEarlyStopAndLimit(t *testing.T) {
	b := subPinSeed(t)
	s := &Service{Store: b.f.st}
	ctx := context.Background()

	// Already at limit returns immediately without modifying out.
	pre := []int64{999}
	got, err := s.staleFiles(ctx, 1, pre, map[int64]bool{999: true})
	if err != nil || len(got) != 1 || got[0] != 999 {
		t.Fatalf("early stop got=%v err=%v", got, err)
	}

	// Asking for 2 files returns strictly unlooked files in ascending f.id order.
	got, err = s.staleFiles(ctx, 2, nil, map[int64]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] >= got[1] {
		t.Fatalf("expected 2 ascending unlooked IDs, got %v", got)
	}
	if got[0] == b.epFile[0] || got[1] == b.epFile[0] {
		t.Fatalf("expected looked episode 0 to be skipped when limit met by unlooked files, got %v", got)
	}
}
