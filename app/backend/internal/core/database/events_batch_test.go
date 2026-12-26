package database

import (
	"context"
	"testing"
	"time"
)

func TestAddEventsBatch(t *testing.T) {
	st, err := Open(t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	var hooked int
	st.OnEvent(func(e Event) { hooked++ })

	const n = 200
	singles := make([]*Event, n)
	for i := range n {
		singles[i] = &Event{Kind: "test_single", Summary: "single", Data: map[string]any{"i": i}}
	}
	t0 := time.Now()
	for _, e := range singles {
		if err := st.AddEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	singleDur := time.Since(t0)

	batch := make([]*Event, n)
	for i := range n {
		batch[i] = &Event{Kind: "test_batch", Summary: "batch", Data: map[string]any{"i": i}}
	}
	t1 := time.Now()
	if err := st.AddEvents(ctx, batch); err != nil {
		t.Fatal(err)
	}
	batchDur := time.Since(t1)

	if hooked != 2*n {
		t.Fatalf("hooked = %d, want %d", hooked, 2*n)
	}
	for i, e := range batch {
		if e.ID == 0 {
			t.Fatalf("batch[%d] ID not set", i)
		}
	}
	t.Logf("AddEvent x%d: %v | AddEvents(%d): %v | speedup=%.1fx", n, singleDur, n, batchDur, float64(singleDur)/float64(batchDur))
}
