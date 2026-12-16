package suggest

import (
	"context"
	"testing"
	"time"
)

type askerKey struct{}

type refSource chan string

func (s refSource) List(_ context.Context, q Request) ([]Item, error) {
	s <- q.Ref
	return nil, nil
}

// Askers take turns, and a call that gives up leaves the queue.
func TestPacedTakesTurns(t *testing.T) {
	got := make(refSource, 8)
	p := &Paced{Source: got, Gap: 100 * time.Millisecond, Who: func(ctx context.Context) int64 {
		n, _ := ctx.Value(askerKey{}).(int64)
		return n
	}}
	queued := func() (n int) {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, q := range p.wait {
			n += len(q)
		}
		return n
	}
	ask := func(ctx context.Context, who int64, ref string, waiting int) {
		go func() { _, _ = p.List(context.WithValue(ctx, askerKey{}, who), Request{Ref: ref}) }()
		for queued() != waiting {
			time.Sleep(time.Millisecond)
		}
	}
	ctx := context.Background()
	leaving, leave := context.WithCancel(ctx)
	_, _ = p.List(context.WithValue(ctx, askerKey{}, int64(1)), Request{Ref: "a1"}) // goes at once
	ask(ctx, 1, "a2", 1)
	ask(leaving, 1, "gone", 2)
	ask(ctx, 1, "a3", 3)
	ask(ctx, 2, "b1", 4)
	leave()
	for _, want := range []string{"a1", "a2", "b1", "a3"} {
		select {
		case ref := <-got:
			if ref != want {
				t.Fatalf("got %s, want %s", ref, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s never went", want)
		}
	}
}
