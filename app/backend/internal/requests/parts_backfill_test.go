package requests

import (
	"context"
	"testing"
	"time"
)

func TestStartBackfillPartsTrackedByWait(t *testing.T) {
	s := &Service{PrefetchParts: false}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.StartBackfillParts(ctx)

	done := make(chan struct{})
	go func() {
		s.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Service.Wait did not return after StartBackfillParts exited")
	}
}
