package mediaservers

import (
	"context"
	"time"
)

// WatchedWhen answers when the person last watched each title, by title id,
// from their linked accounts, Trakt and Simkl. A play without a date counts
// as watched with an unknown date: the zero time. Off, or a
// person with no linked account, answers nothing. The second answer says the
// person has an account linked (or history from Trakt or Simkl). The owner's own extras
// (Kodi, marks set here) are left out, as in RecentShows.
func WatchedWhen(ctx context.Context, q watchReader, userID int64) (map[int64]time.Time, bool, error) {
	out := map[int64]time.Time{}
	if userID == 0 || !WatchHistoryOn(ctx, q) {
		return out, false, nil
	}
	mine, err := accountsOf(ctx, q, userID)
	if err != nil {
		return nil, false, err
	}
	query := "SELECT title_id, last_watched_at FROM trakt_watch_state WHERE user_id = ? UNION ALL SELECT title_id, last_watched_at FROM simkl_watch_state WHERE user_id = ?"
	args := []any{userID, userID}
	for _, a := range mine {
		query += " UNION ALL SELECT title_id, last_watched_at FROM watch_state WHERE media_server_id = ? AND account_key = ?"
		args = append(args, a.server, a.key)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var at *string
		if err := rows.Scan(&id, &at); err != nil {
			return nil, false, err
		}
		var when time.Time
		if at != nil && len(*at) >= 10 {
			when, _ = time.Parse("2006-01-02", (*at)[:10])
		}
		if cur, ok := out[id]; !ok || when.After(cur) {
			out[id] = when
		}
	}
	return out, len(mine) > 0 || len(out) > 0, rows.Err()
}

// latestWatchedSQL builds the per-user MAX(last_watched_at) query across
// Trakt, Simkl, and each linked media server account. Shared between
// LatestWatchedAt and its EXPLAIN QUERY PLAN test.
func latestWatchedSQL(userID int64, mine []watchAccount) (string, []any) {
	query := "SELECT MAX(last_watched_at) FROM trakt_watch_state WHERE user_id = ?" +
		" UNION ALL SELECT MAX(last_watched_at) FROM simkl_watch_state WHERE user_id = ?"
	args := []any{userID, userID}
	for _, a := range mine {
		query += " UNION ALL SELECT MAX(last_watched_at) FROM watch_state WHERE media_server_id = ? AND account_key = ?"
		args = append(args, a.server, a.key)
	}
	return query, args
}

// LatestWatchedAt returns the person's newest completed watch timestamp
// across linked media servers (Plex, Silo, Jellyfin, Emby), Trakt, and Simkl.
// Unlike WatchedWhen, it keeps full timestamp precision so two plays on the
// same day are distinguishable. The second value reports whether the person
// has a linked account or any watch-state row.
func LatestWatchedAt(ctx context.Context, q watchReader, userID int64) (time.Time, bool, error) {
	var latest time.Time
	if userID == 0 || !WatchHistoryOn(ctx, q) {
		return latest, false, nil
	}
	mine, err := accountsOf(ctx, q, userID)
	if err != nil {
		return latest, false, err
	}
	query, args := latestWatchedSQL(userID, mine)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return latest, false, err
	}
	defer rows.Close()
	sawAny := false
	for rows.Next() {
		var at *string
		if err := rows.Scan(&at); err != nil {
			return latest, false, err
		}
		if at == nil || *at == "" {
			continue
		}
		sawAny = true
		when := parseWatchTimestamp(*at)
		if !when.IsZero() && when.After(latest) {
			latest = when
		}
	}
	return latest, len(mine) > 0 || sawAny, rows.Err()
}

// parseWatchTimestamp parses RFC3339Nano, RFC3339, or YYYY-MM-DD timestamps.
func parseWatchTimestamp(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	if len(raw) >= 10 {
		if t, err := time.Parse("2006-01-02", raw[:10]); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
