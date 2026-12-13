package health

import (
	"context"
	"database/sql"
	"math"
	"time"
)

const (
	// readingsKept is how long daily free space readings stay.
	readingsKept = 90 * 24 * time.Hour
	// paceWindow is how far back the filling pace looks.
	paceWindow = 30 * 24 * time.Hour
	// paceMin is how many daily readings a pace needs.
	paceMin = 7
	// fullFarthest is the furthest date worth saying.
	fullFarthest = 365
)

// keepReading stores today's free space for a folder, once a day, from the
// reading the check has just taken. A failed write is tried again next check.
func (e *Engine) keepReading(ctx context.Context, path string, free int64) {
	now := e.now()
	day := now.Format(time.DateOnly)
	e.mu.Lock()
	done := e.read[path] == day
	e.mu.Unlock()
	if done {
		return
	}
	err := storeReading(ctx, e.Store, path, day, free, now.Add(-readingsKept).Format(time.DateOnly))
	if err != nil {
		return
	}
	e.mu.Lock()
	if e.read == nil {
		e.read = map[string]string{}
	}
	e.read[path] = day
	e.mu.Unlock()
}

// daysToFull is how many days until the folder's disk is full at the pace of
// the last 30 days. ok is false with too few readings, when the disk is not
// filling, or when the date is over a year away.
func daysToFull(ctx context.Context, q *sql.DB, path string, free int64, now time.Time) (days int, ok bool) {
	rows, err := readingsSince(ctx, q, path, now.Add(-paceWindow).Format(time.DateOnly))
	if err != nil {
		return 0, false
	}
	defer rows.Close()
	var n, sx, sy, sxx, sxy float64
	for rows.Next() {
		var day string
		var f int64
		if rows.Scan(&day, &f) != nil {
			return 0, false
		}
		t, err := time.Parse(time.DateOnly, day)
		if err != nil {
			continue
		}
		x, y := t.Sub(now).Hours()/24, float64(f)
		n, sx, sy, sxx, sxy = n+1, sx+x, sy+y, sxx+x*x, sxy+x*y
	}
	if rows.Err() != nil || n < paceMin || free < 0 {
		return 0, false
	}
	// The slope of a line through the readings, so one odd day moves it little.
	perDay := -(n*sxy - sx*sy) / (n*sxx - sx*sx)
	// Under 1 MB a day is noise, not filling.
	if !(perDay >= 1<<20) {
		return 0, false
	}
	d := math.Ceil(float64(free) / perDay)
	if d > fullFarthest {
		return 0, false
	}
	return int(d), true
}
