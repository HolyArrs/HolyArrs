package metadata

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

func explainLookupPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN %q: %v", query, err)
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

func TestLookupCacheTrimAndCapQueryPlans(t *testing.T) {
	t.Parallel()
	_, s := usageCache(t)
	db := s.Read()

	hi, ok := prefixUpperBound("extras|")
	if !ok || hi != "extras}" {
		t.Fatalf("prefixUpperBound(extras|) = (%q, %v)", hi, ok)
	}

	countPlan := explainLookupPlan(t, db, trimPrefixCountRangeSQL, "extras|", hi)
	if !strings.Contains(countPlan, "COVERING INDEX") || strings.Contains(countPlan, "SCAN lookup_cache") {
		t.Errorf("trimPrefixCountRangeSQL should use covering PK index, got: %s", countPlan)
	}

	deletePlan := explainLookupPlan(t, db, trimPrefixDeleteRangeSQL, "extras|", hi, 20000)
	if !strings.Contains(deletePlan, "SEARCH lookup_cache USING INDEX") || strings.Contains(deletePlan, "SCAN lookup_cache") {
		t.Errorf("trimPrefixDeleteRangeSQL should range-search PK index, got: %s", deletePlan)
	}

	capPlan := explainLookupPlan(t, db, capToDeleteBatchSQL, `["a","b"]`)
	if !strings.Contains(capPlan, "sqlite_autoindex_lookup_cache_1") || strings.Contains(capPlan, "SCAN lookup_cache") {
		t.Errorf("capToDeleteBatchSQL should use PK index, got: %s", capPlan)
	}
}

func TestLookupCacheTrimPrefixRangeAndCase(t *testing.T) {
	t.Parallel()
	c, _ := usageCache(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)
	exp := base.Add(24 * time.Hour)

	// Five rows under "extras|", plus sibling/uppercase prefixes that must stay untouched.
	for i := 1; i <= 5; i++ {
		if err := c.Put(ctx, fmt.Sprintf("extras|%d", i), []byte(`{"n":1}`), base.Add(time.Duration(i)*time.Second), exp); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"EXTRAS|1", "extra|1", "extras}|1", "wiki|1"} {
		if err := c.Put(ctx, k, []byte(`{"n":1}`), base, exp); err != nil {
			t.Fatal(err)
		}
	}

	// Below cap: no-op, nothing dropped.
	if err := c.TrimPrefix(ctx, "extras|", 5); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := c.Get(ctx, "extras|1", base); !ok {
		t.Fatal("extras|1 should remain when count <= keep")
	}

	// Trim to newest 2 under "extras|": 1..3 go, 4..5 and all non-matching prefixes stay.
	if err := c.TrimPrefix(ctx, "extras|", 2); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if _, ok, _ := c.Get(ctx, fmt.Sprintf("extras|%d", i), base); ok {
			t.Errorf("extras|%d should have been trimmed", i)
		}
	}
	for i := 4; i <= 5; i++ {
		if _, ok, _ := c.Get(ctx, fmt.Sprintf("extras|%d", i), base); !ok {
			t.Errorf("extras|%d should have been kept", i)
		}
	}
	for _, k := range []string{"EXTRAS|1", "extra|1", "extras}|1", "wiki|1"} {
		if _, ok, _ := c.Get(ctx, k, base); !ok {
			t.Errorf("non-matching key %q should not be trimmed", k)
		}
	}

	// keep=0 drops all remaining rows under "extras|".
	if err := c.TrimPrefix(ctx, "extras|", 0); err != nil {
		t.Fatal(err)
	}
	for i := 4; i <= 5; i++ {
		if _, ok, _ := c.Get(ctx, fmt.Sprintf("extras|%d", i), base); ok {
			t.Errorf("extras|%d should have been dropped with keep=0", i)
		}
	}
}

func TestPrefixUpperBoundEdges(t *testing.T) {
	t.Parallel()
	if hi, ok := prefixUpperBound(""); ok || hi != "" {
		t.Fatalf("empty prefix: got (%q, %v)", hi, ok)
	}
	if hi, ok := prefixUpperBound("\xff\xff"); ok || hi != "" {
		t.Fatalf("all-0xff prefix: got (%q, %v)", hi, ok)
	}
	if hi, ok := prefixUpperBound("a\xff"); !ok || hi != "b" {
		t.Fatalf("a\\xff: got (%q, %v), want (\"b\", true)", hi, ok)
	}
}
