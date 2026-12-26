package importer

import (
	"context"
	"sync/atomic"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

var byHand atomic.Int32

// ByHandRunning counts the imports a person or a watched folder started that
// place files right now or wait for their turn to. They have no Job, so
// nothing in the database says it.
func ByHandRunning() int { return int(byHand.Load()) }

// byHandStarts counts one more until the returned func is called.
func byHandStarts() func() {
	byHand.Add(1)
	return func() { byHand.Add(-1) }
}

// RunningTitle names the title of the import that runs right now, or "" when
// it can't be told.
func RunningTitle(ctx context.Context, q database.Querier) string {
	var name string
	if err := q.QueryRowContext(ctx, `SELECT t.name FROM jobs q JOIN downloads d ON d.id = json_extract(q.subject, '$.id')
		JOIN json_each(d.slot_ids) j JOIN slots s ON s.id = j.value JOIN items i ON i.id = s.item_id JOIN titles t ON t.id = i.title_id
		WHERE q.kind = ? AND q.state = 'running' AND json_extract(q.subject, '$.type') = 'download' ORDER BY q.id LIMIT 1`, KindImport).Scan(&name); err != nil {
		return ""
	}
	return name
}
