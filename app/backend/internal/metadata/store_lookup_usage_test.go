package metadata

import (
	"bytes"
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func usageCache(t *testing.T) (LookupCache, *database.Store) {
	t.Helper()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return LookupCache{Store: s}, s
}

func big(n int) []byte { return []byte(`{"v":"` + strings.Repeat("abcdef ", n) + `"}`) }

func TestPackedAnswersReadBackAndShrink(t *testing.T) {
	c, s := usageCache(t)
	ctx, now := context.Background(), time.Now()
	body := big(2000)
	if err := c.Put(ctx, "details|1", body, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.Get(ctx, "details|1", now)
	if err != nil || !ok || !bytes.Equal(got, body) {
		t.Fatalf("read back: ok=%v err=%v same=%v", ok, err, bytes.Equal(got, body))
	}
	var stored int
	_ = s.Read().QueryRow("SELECT length(body) FROM lookup_cache WHERE key='details|1'").Scan(&stored)
	if stored >= len(body)/4 {
		t.Fatalf("stored %d bytes for a %d byte answer: not packed", stored, len(body))
	}
	many, _ := c.GetMany(ctx, []string{"details|1"}, now)
	if !bytes.Equal(many["details|1"], body) {
		t.Fatal("GetMany did not unpack")
	}
}

func TestPackOldRewritesPlainRowsAndKeepsThemReadable(t *testing.T) {
	c, s := usageCache(t)
	ctx, now := context.Background(), time.Now()
	body := big(1500)
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO lookup_cache (key, body, fetched_at, expires_at) VALUES ('wiki|a', ?, ?, ?)", body, database.FormatTime(now), database.FormatTime(now.Add(time.Hour)))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	n, err := c.PackOld(ctx, 10)
	if err != nil || n != 1 {
		t.Fatalf("PackOld = %d, %v", n, err)
	}
	if n, _ = c.PackOld(ctx, 10); n != 0 {
		t.Fatalf("second pass packed %d", n)
	}
	got, ok, _ := c.Get(ctx, "wiki|a", now)
	if !ok || !bytes.Equal(got, body) {
		t.Fatal("packed row no longer reads back")
	}
}

func TestUsageClearAndCap(t *testing.T) {
	c, _ := usageCache(t)
	ctx := context.Background()
	old, recent := time.Now().Add(-10*24*time.Hour), time.Now()
	put := func(k string, at time.Time) {
		if err := c.Put(ctx, k, []byte(`{"v":"`+k+strings.Repeat("x", 600)+`"}`+strings.Repeat(string(rune('a'+len(k)%20)), 300)), at, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	put("details|old", old)
	put("details|new", recent)
	put("wiki|new", recent)
	u, err := c.Usage(ctx)
	if err != nil || len(u) != 2 || u[0].Kind != "details" && u[0].Kind != "wiki" {
		t.Fatalf("usage = %+v %v", u, err)
	}
	if n, err := c.Clear(ctx, time.Now().Add(-3*24*time.Hour)); err != nil || n != 2 {
		t.Fatalf("clear last days removed %d, %v", n, err)
	}
	if _, ok, _ := c.Get(ctx, "details|old", time.Now()); !ok {
		t.Fatal("the old answer must survive a clear of the last days")
	}
	put("details|b", recent)
	put("details|c", recent)
	var total int64
	for _, x := range mustUsage(t, c) {
		total += x.Bytes
	}
	if n, err := c.CapTo(ctx, total/2); err != nil || n < 1 {
		t.Fatalf("cap removed %d, %v", n, err)
	}
	if _, ok, _ := c.Get(ctx, "details|old", time.Now()); ok {
		t.Fatal("cap must drop the oldest answer first")
	}
	if n, err := c.Clear(ctx, time.Time{}); err != nil || n < 1 {
		t.Fatalf("wipe removed %d, %v", n, err)
	}
	if len(mustUsage(t, c)) != 0 {
		t.Fatal("wipe left rows")
	}
}

func mustUsage(t *testing.T, c LookupCache) []CacheUse {
	t.Helper()
	u, err := c.Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestLookupCacheUsagePlan(t *testing.T) {
	c, s := usageCache(t)
	ctx, now := context.Background(), time.Now()
	for i := range 20 {
		k := "details|m" + string(rune('a'+i))
		if i%3 == 0 {
			k = "plain" + string(rune('a'+i))
		}
		if err := c.Put(ctx, k, big(200), now, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	wantUsage := mustUsage(t, c)
	var wantTotal int64
	if err := s.Read().QueryRowContext(ctx, lookupCacheTotalBytesSQL).Scan(&wantTotal); err != nil {
		t.Fatal(err)
	}

	checkPlan := func(name, query string, forbid string) {
		t.Helper()
		rows, err := s.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var details []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			details = append(details, detail)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		plan := strings.Join(details, " | ")
		if !strings.Contains(plan, "lookup_cache_usage") {
			t.Fatalf("%s plan did not use lookup_cache_usage: %s", name, plan)
		}
		if forbid != "" && strings.Contains(plan, forbid) {
			t.Fatalf("%s plan unexpectedly contained %q: %s", name, forbid, plan)
		}

		// Confirm the statement never reads body blobs from the table cursor.
		// In Usage, SQLite may seek table cursor 0 once per group to read key (col 0)
		// for the output alias, so forbid any read of body (col 1) on cursor 0.
		opRows, err := s.Read().QueryContext(ctx, "EXPLAIN "+query)
		if err != nil {
			t.Fatal(err)
		}
		defer opRows.Close()
		for opRows.Next() {
			var addr, p1, p2, p3, p5 int
			var opcode string
			var p4, comment sql.NullString
			if err := opRows.Scan(&addr, &opcode, &p1, &p2, &p3, &p4, &p5, &comment); err != nil {
				t.Fatal(err)
			}
			if opcode == "Column" && p1 == 0 && p2 == 1 {
				t.Fatalf("%s plan read body blob from lookup_cache table: %s", name, plan)
			}
		}
		if err := opRows.Err(); err != nil {
			t.Fatal(err)
		}
	}

	checkPlan("Usage", lookupCacheUsageSQL, "USE TEMP B-TREE FOR GROUP BY")
	checkPlan("CapTo", lookupCacheTotalBytesSQL, "")

	// Compare output against the unindexed table scan.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP INDEX lookup_cache_usage")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	gotUsage := mustUsage(t, c)
	var gotTotal int64
	if err := s.Read().QueryRowContext(ctx, lookupCacheTotalBytesSQL).Scan(&gotTotal); err != nil {
		t.Fatal(err)
	}
	if len(gotUsage) != len(wantUsage) || gotTotal != wantTotal {
		t.Fatalf("indexed vs unindexed mismatch: usage=%v vs %v total=%d vs %d", wantUsage, gotUsage, wantTotal, gotTotal)
	}
	for i := range wantUsage {
		if wantUsage[i] != gotUsage[i] {
			t.Fatalf("usage[%d] mismatch: indexed=%+v unindexed=%+v", i, wantUsage[i], gotUsage[i])
		}
	}
}
