package importer

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestImporterLockRunSerializesAndCleansUp(t *testing.T) {
	im := &Importer{}

	// Distinct IDs can hold locks concurrently.
	unlock1 := im.lockRun(1)
	unlock2 := im.lockRun(2)
	unlock2()
	unlock1()

	im.runsMu.Lock()
	if n := len(im.runs); n != 0 {
		im.runsMu.Unlock()
		t.Fatalf("expected 0 run lock entries after unlock, got %d", n)
	}
	im.runsMu.Unlock()

	// Same ID serializes.
	var inCrit atomic.Int32
	var maxCrit atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := im.lockRun(42)
			defer unlock()
			cur := inCrit.Add(1)
			for {
				prev := maxCrit.Load()
				if cur <= prev || maxCrit.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			inCrit.Add(-1)
		}()
	}
	wg.Wait()
	if got := maxCrit.Load(); got != 1 {
		t.Fatalf("expected max concurrency 1 for same download ID, got %d", got)
	}
	im.runsMu.Lock()
	n := len(im.runs)
	im.runsMu.Unlock()
	if n != 0 {
		t.Fatalf("expected 0 run lock entries after contention test, got %d", n)
	}
}
