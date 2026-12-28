package mediafiles

import (
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// Home asks this for each Item that arrived lately: it must go by index from
// those Items, never read all Slots.
func TestFirstArrivalsPlanUsesIndexes(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	rows, err := s.Read().Query("EXPLAIN QUERY PLAN "+firstArrivalsSQL, "[3,4]")
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(plan, " / ")
	// Joining the older copies took 7 s for a show of 2,000 episodes when
	// SQLite picked the wrong order. The Slots keep the time now, so no other
	// table is searched and no index is built for the query.
	if strings.Contains(all, "AUTOMATIC") {
		t.Errorf("builds an index for the query: %s", all)
	}
	for _, d := range plan {
		if strings.HasPrefix(d, "SEARCH ") && !strings.HasPrefix(d, "SEARCH slots ") {
			t.Errorf("searches another table (%s): %s", d, all)
		}
	}
	for _, d := range plan {
		if d == "SCAN slots" || strings.HasPrefix(d, "SCAN slots ") {
			t.Errorf("reads every Slot (%s): %s", d, all)
		}
	}
	if !strings.Contains(all, "(item_id=?)") {
		t.Errorf("plan lacks (item_id=?): %s", all)
	}
}
