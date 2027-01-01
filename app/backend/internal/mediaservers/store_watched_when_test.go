package mediaservers

import (
	"context"
	"database/sql"
	"testing"
)

// WatchedWhen gives each title's latest play for the person's own accounts
// only, says whether they are linked, and answers nothing with history off.
func TestWatchedWhen(t *testing.T) {
	w, movie, show := mineWorld(t)
	seen(t, w, "Plex", "22", "ana", show, 1, 1)
	seen(t, w, "Plex", "22", "ana", movie, 0, 0)
	seen(t, w, "Plex", "33", "kid", show, 3, 1)
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE watch_state SET last_watched_at = '2026-05-02T20:00:00Z' WHERE account_key = '22' AND title_id = ?`, show)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, linked, err := WatchedWhen(context.Background(), w.s.Read(), 7)
	if err != nil || !linked {
		t.Fatalf("ana linked=%v err=%v", linked, err)
	}
	if len(got) != 2 || got[show].Format("2006-01-02") != "2026-05-02" || !got[movie].IsZero() {
		t.Fatalf("ana %v", got)
	}
	// Bo has no link; Rae R is linked and watched nothing.
	if got, linked, _ := WatchedWhen(context.Background(), w.s.Read(), 9); linked || len(got) != 0 {
		t.Fatalf("bo %v %v", got, linked)
	}
	if got, linked, _ := WatchedWhen(context.Background(), w.s.Read(), 8); !linked || len(got) != 0 {
		t.Fatalf("rae %v %v", got, linked)
	}
	watchOn(t, w, false)
	if got, linked, _ := WatchedWhen(context.Background(), w.s.Read(), 7); linked || len(got) != 0 {
		t.Fatalf("history off: %v %v", got, linked)
	}
}

// LatestWatchedAt keeps full RFC3339 precision (distinguishing two plays on
// the same day) and uses indexed PK prefix lookups (no full table SCAN).
func TestLatestWatchedAtAndPlan(t *testing.T) {
	w, movie, show := mineWorld(t)
	seen(t, w, "Plex", "22", "ana", movie, 0, 0)
	seen(t, w, "Plex", "22", "ana", show, 1, 1)
	seen(t, w, "Plex", "33", "kid", show, 2, 1)
	err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE watch_state SET last_watched_at = '2026-05-02T10:00:00Z' WHERE account_key = '22' AND title_id = ?`, movie); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE watch_state SET last_watched_at = '2026-05-02T20:15:30Z' WHERE account_key = '22' AND title_id = ?`, show); err != nil {
			return err
		}
		// Kid's newer watch must not leak to ana.
		_, err := tx.Exec(`UPDATE watch_state SET last_watched_at = '2026-05-03T09:00:00Z' WHERE account_key = '33' AND title_id = ?`, show)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, linked, err := LatestWatchedAt(context.Background(), w.s.Read(), 7)
	if err != nil || !linked {
		t.Fatalf("ana linked=%v err=%v", linked, err)
	}
	if want := "2026-05-02T20:15:30Z"; got.Format("2006-01-02T15:04:05Z") != want {
		t.Fatalf("ana latest = %s, want %s", got.Format("2006-01-02T15:04:05Z"), want)
	}
	mine, err := accountsOf(context.Background(), w.s.Read(), 7)
	if err != nil {
		t.Fatal(err)
	}
	query, args := latestWatchedSQL(7, mine)
	rows, err := w.s.Read().QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		t.Logf("EQP id=%d parent=%d detail=%s", id, parent, detail)
		if len(detail) >= 4 && detail[:4] == "SCAN" {
			t.Fatalf("unexpected full table scan in latestWatchedSQL plan: %s", detail)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// History off clears result and linked flag.
	watchOn(t, w, false)
	if got, linked, err := LatestWatchedAt(context.Background(), w.s.Read(), 7); err != nil || linked || !got.IsZero() {
		t.Fatalf("history off: got=%v linked=%v err=%v", got, linked, err)
	}
}
