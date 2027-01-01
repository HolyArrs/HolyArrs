package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// A Job that asks to run again finds, on its next run, the result it set before
// it asked. A grab counts its waits for a Source that way.
func TestRunAgainKeepsTheResult(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	q := New(s, Options{Workers: 1, PollInterval: 5 * time.Millisecond})
	seen := make(chan any, 2)
	q.Handle("grab_release", func(_ context.Context, r *Run) error {
		seen <- r.Job.Result["waits"]
		if r.Job.Result["waits"] == nil {
			r.SetResult(map[string]any{"waits": 1})
			r.RunAgain(time.Millisecond)
		}
		return nil
	})
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer q.Stop()
	if _, _, err := q.Enqueue(ctx, "grab_release", nil, nil, "", database.System); err != nil {
		t.Fatal(err)
	}
	for i, want := range []any{nil, float64(1)} {
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("run %d saw %v, want %v", i+1, got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("run %d did not start", i+1)
		}
	}
}
