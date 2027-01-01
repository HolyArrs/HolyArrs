package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func TestActiveIDsByKind(t *testing.T) {
	s := newStore(t, t.TempDir())
	defer s.Close()
	ctx := context.Background()
	q := New(s, Options{})
	later := time.Now().UTC().Add(time.Hour)

	id1, _, err := q.EnqueueAt(ctx, "subtitle_search", &database.Subject{Type: "file", ID: 1}, nil, "sub:1", database.System, later)
	if err != nil {
		t.Fatal(err)
	}
	id2, _, err := q.EnqueueAt(ctx, "subtitle_search", &database.Subject{Type: "file", ID: 2}, nil, "sub:2", database.System, later)
	if err != nil {
		t.Fatal(err)
	}
	id3, _, err := q.EnqueueAt(ctx, "subtitle_search", &database.Subject{Type: "file", ID: 3}, nil, "sub:3", database.System, later)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := q.EnqueueAt(ctx, "other_kind", &database.Subject{Type: "file", ID: 4}, nil, "other:4", database.System, later); err != nil {
		t.Fatal(err)
	}
	if err := q.Cancel(ctx, id2); err != nil {
		t.Fatal(err)
	}

	active, err := ActiveIDsByKind(ctx, s.Read(), "subtitle_search", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 2 || active[0] != id1 || active[1] != id3 {
		t.Fatalf("ActiveIDsByKind = %v, want [%d %d]", active, id1, id3)
	}

	// Limit is clamped to 1..1000.
	one, err := ActiveIDsByKind(ctx, s.Read(), "subtitle_search", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 || one[0] != id1 {
		t.Fatalf("clamped ActiveIDsByKind = %v, want [%d]", one, id1)
	}
}

func TestActiveIDsQueryPlan(t *testing.T) {
	s := newStore(t, t.TempDir())
	defer s.Close()

	activePlan := explainPlan(t, s.Read(), ActiveIDsByKindSQL, "subtitle_search", 1000)
	if !strings.Contains(activePlan, "USING INDEX jobs_next") {
		t.Fatalf("ActiveIDsByKindSQL plan should use jobs_next, got:\n%s", activePlan)
	}
}
