package hooks

import (
	"fmt"
	"testing"
	"time"
)

func TestDetailsMissedSweepsExpiredAndCaps(t *testing.T) {
	r := &Registry{}
	now := time.Now()
	expired := now.Add(-detailsRetry - time.Second)
	for i := range detailsMissedCap {
		r.recordDetailsMiss(fmt.Sprintf("movie|%d", i), expired)
	}
	r.recordDetailsMiss("movie|new", now)

	r.detailsMissedMu.Lock()
	n := len(r.detailsMissed)
	r.detailsMissedMu.Unlock()
	if n != 1 {
		t.Fatalf("expected expired misses to be swept leaving 1 entry, got %d", n)
	}
	if !r.detailsMissRecent("movie|new", now) {
		t.Fatal("expected recent miss to remain cached")
	}

	// Fill with fresh entries past cap; cache must stay bounded.
	for i := range detailsMissedCap + 200 {
		r.recordDetailsMiss(fmt.Sprintf("show|%d", i), now)
	}
	r.detailsMissedMu.Lock()
	n = len(r.detailsMissed)
	r.detailsMissedMu.Unlock()
	if n > detailsMissedCap {
		t.Fatalf("detailsMissed grew to %d, want <= %d", n, detailsMissedCap)
	}
}
