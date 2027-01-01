package music

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func TestSideKeptBatchMatchesSideKept(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	a := New(Server{Store: s})
	now := time.Now()
	c := metadata.LookupCache{Store: s}

	// 1) In-memory hit (stored on a only).
	a.sideRemember("mem-hit", SideRow{At: now, V: json.RawMessage(`{"extract":"mem"}`)})
	// 2) Disk-only hit (read after restart via b).
	diskRow, _ := json.Marshal(SideRow{At: now, V: json.RawMessage(`{"extract":"disk"}`)})
	if err := c.Put(ctx, musicSidePrefix+"disk-hit", diskRow, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// 3) Stored miss.
	missRow, _ := json.Marshal(SideRow{At: now, Miss: true})
	if err := c.Put(ctx, musicSidePrefix+"miss", missRow, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// 4) Expired entry.
	expRow, _ := json.Marshal(SideRow{At: now.Add(-2 * time.Hour), V: json.RawMessage(`{"extract":"old"}`)})
	if err := c.Put(ctx, musicSidePrefix+"expired", expRow, now.Add(-2*time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}

	gotA := a.SideKeptBatch(ctx, []string{"mem-hit", "mem-hit", "disk-hit", "miss", "expired", "absent", ""})
	if string(gotA["mem-hit"]) != `{"extract":"mem"}` {
		t.Fatalf("mem-hit = %s", gotA["mem-hit"])
	}
	if string(gotA["disk-hit"]) != `{"extract":"disk"}` {
		t.Fatalf("disk-hit = %s", gotA["disk-hit"])
	}
	for _, k := range []string{"miss", "expired", "absent", ""} {
		if _, ok := gotA[k]; ok {
			t.Errorf("unexpected key %q in batch result: %s", k, gotA[k])
		}
	}

	// Parity against SideKept after restart.
	b := New(Server{Store: s})
	keys := []string{"disk-hit", "miss", "expired", "absent"}
	gotB := b.SideKeptBatch(ctx, keys)
	for _, k := range keys {
		wantV, wantOk := b.SideKept(ctx, k)
		gotV, gotOk := gotB[k]
		if gotOk != wantOk || string(gotV) != string(wantV) {
			t.Errorf("key %q: batch=(%s,%v) single=(%s,%v)", k, gotV, gotOk, wantV, wantOk)
		}
	}
}
