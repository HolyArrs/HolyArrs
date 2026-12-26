package downloads

import (
	"context"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func TestHotPollerQueryPlans(t *testing.T) {
	st, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	explain := func(sql string) string {
		rows, err := st.Read().QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+sql)
		if err != nil {
			t.Fatalf("EXPLAIN %s: %v", sql, err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			out = append(out, detail)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return strings.Join(out, " | ")
	}

	if got := explain(orphanCandidatesSQL); !strings.Contains(got, "downloads_live_state") {
		t.Fatalf("orphanCandidatesSQL did not use downloads_live_state: %s", got)
	}
	if got := explain(adoptOutsideSQL); !strings.Contains(got, "client_links") {
		t.Fatalf("adoptOutsideSQL unexpected plan: %s", got)
	}
}
