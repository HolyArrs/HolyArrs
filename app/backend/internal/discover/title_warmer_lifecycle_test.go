package discover

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestTitleWarmerStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := &TitleWarmer{}
	w.SetContext(ctx)
	w.Warm("en", nil)

	cancel()
	waitDone := make(chan struct{})
	go func() {
		w.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("TitleWarmer.Wait did not return promptly after context cancel")
	}
}

func TestTitleWarmerEnqueueDueDoesNotDeadlock(t *testing.T) {
	w := &TitleWarmer{
		queue:  make(chan warmJob, 1000),
		listed: map[string]warmMark{},
	}
	stale := time.Now().Add(-TitleWarmFresh - time.Minute)
	for i := range 1200 {
		w.listed[fmt.Sprintf("movie|%d|en", i+1)] = warmMark{listed: time.Now(), warmed: stale}
	}
	done := make(chan struct{})
	go func() {
		w.enqueueDue(context.Background(), time.Now())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("enqueueDue blocked when >1000 titles were due")
	}
	if got := len(w.queue); got != 1000 {
		t.Fatalf("expected queue filled to 1000 without blocking, got %d", got)
	}
}
