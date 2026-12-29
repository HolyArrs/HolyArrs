package downloads

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func explainDLPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain %q: %v", query, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b, c int
		var detail string
		if err := rows.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		out = append(out, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	return strings.Join(out, " / ")
}

func TestStorePerfQueryPlans(t *testing.T) {
	t.Parallel()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	db := s.Read()

	for _, tc := range []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{"isHidden", isHiddenSQL, []any{1, "deadbeef"}, "dl_items_downloader_lower_key (downloader_id=? AND <expr>=?)"},
		{"hiddenKeysFor", hiddenKeysForSQL, []any{1, `["deadbeef"]`}, "dl_items_downloader_lower_key (downloader_id=? AND <expr>=?)"},
		{"neverSeenByKey", neverSeenByKeySQL, []any{1, "deadbeef", "2026-01-01T00:00:00Z"}, "dl_items_downloader_lower_key (downloader_id=? AND <expr>=?)"},
		{"UnconfirmedSends", unconfirmedSendsSQL, nil, "downloader_attempts_by_downloader (downloader_id=? AND state=?)"},
	} {
		plan := explainDLPlan(t, db, tc.query, tc.args...)
		if !strings.Contains(plan, tc.want) {
			t.Errorf("%s plan %q does not contain %q", tc.name, plan, tc.want)
		}
	}
}

func TestStorePerfBehavior(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	var dlID int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO downloaders (name, protocol, adapter, url, category, priority, created_at, created_by, updated_at, updated_by)
			VALUES ('qBit', 'torrent', 'qbittorrent', 'http://localhost', '', 1, '2026-01-01T00:00:00Z', 'sys', '2026-01-01T00:00:00Z', 'sys')`)
		if err != nil {
			return err
		}
		dlID, _ = res.LastInsertId()
		if _, err := tx.Exec(`INSERT INTO dl_items (downloader_id, key, last_change_at, hidden_at, data) VALUES
			(?, 'ABC123', '2026-02-01T00:00:00Z', '2026-02-01T00:00:00Z', '{}'),
			(?, 'V2HASH', '2026-02-01T00:00:00Z', NULL, '{"AltID":"V1HASH"}')`, dlID, dlID); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO downloader_attempts (downloader_id, release_id, slot_id, marker, category, state, created_at, updated_at) VALUES
			(?, 1, 1, 'm1', '', 'pending', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
			(?, 2, 2, 'm2', '', 'resolved', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
			(?, 3, 3, 'm3', '', 'pending', '2026-03-01T00:00:00Z', '2026-03-01T00:00:00Z')`, dlID, dlID, dlID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if !isHidden(ctx, s.Read(), dlID, "abc123") {
		t.Errorf("isHidden case-insensitive miss")
	}
	if isHidden(ctx, s.Read(), dlID, "v2hash") {
		t.Errorf("isHidden false positive on unhidden row")
	}
	got := hiddenKeysFor(ctx, s.Read(), dlID, []string{"abc123", "ABC123", "v2hash"})
	if len(got) != 1 || !got[clientKey{dlID, "abc123"}] {
		t.Errorf("hiddenKeysFor unexpected: %v", got)
	}
	// Invalid UTF-8 key safely falls back to hiddenKeys.
	if fb := hiddenKeysFor(ctx, s.Read(), dlID, []string{string([]byte{0xff}), "abc123"}); !fb[clientKey{dlID, "abc123"}] {
		t.Errorf("hiddenKeysFor invalid UTF-8 fallback failed: %v", fb)
	}

	m := &Manager{Store: s}
	started := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	if m.neverSeen(ctx, domain.Download{DownloaderID: dlID, ExternalID: "abc123", State: "sent", StartedAt: &started}) {
		t.Errorf("neverSeen should be false for matching primary key")
	}
	if m.neverSeen(ctx, domain.Download{DownloaderID: dlID, ExternalID: "v1hash", State: "sent", StartedAt: &started}) {
		t.Errorf("neverSeen should be false for matching hybrid AltID")
	}
	if !m.neverSeen(ctx, domain.Download{DownloaderID: dlID, ExternalID: "missing", State: "sent", StartedAt: &started}) {
		t.Errorf("neverSeen should be true for missing torrent")
	}

	counts, err := UnconfirmedSends(ctx, s.Read(), time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if counts[dlID] != 1 {
		t.Errorf("UnconfirmedSends = %v, want 1 pending before cutoff", counts)
	}
}
