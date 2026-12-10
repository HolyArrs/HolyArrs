package requests

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestCheckReadySQLPerf(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	const nTitles = 15000
	const nAsks = 200

	err = s.Write(ctx, func(tx *sql.Tx) error {
		var pr int64
		if err := tx.QueryRow("SELECT id FROM pick_rules ORDER BY id LIMIT 1").Scan(&pr); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO users (created_at, created_by, updated_at, updated_by, name, password_hash, role)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', 'alice', '', 'member')`); err != nil {
			return err
		}
		var uid int64
		if err := tx.QueryRow("SELECT last_insert_rowid()").Scan(&uid); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO library_folders (created_at, created_by, updated_at, updated_by, label, kind, path, health)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', 'Movies', 'movie', '/movies', 'ok')`); err != nil {
			return err
		}
		var lfID int64
		if err := tx.QueryRow("SELECT last_insert_rowid()").Scan(&lfID); err != nil {
			return err
		}
		stTitle, err := tx.Prepare(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, gate_driver, name, sort_name, aliases, source_ids, metadata_source, new_parts_policy, release_gate, music_types, why_added, artwork, status, state, keep_up_to_date)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', 'movie', 'none', ?, ?, '[]', '{}', 'tmdb', 'all', 'released', '[]', 'by_hand', '[]', 'released', 'active', 1)`)
		if err != nil {
			return err
		}
		defer stTitle.Close()
		stVer, err := tx.Prepare(`INSERT INTO versions (created_at, created_by, updated_at, updated_by, title_id, label, pick_rules_id, library_folder_id, folder_name, is_main, keep_up_to_date)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, 'Main', ?, ?, 'f', 1, 1)`)
		if err != nil {
			return err
		}
		defer stVer.Close()
		stItem, err := tx.Prepare(`INSERT INTO items (created_at, created_by, updated_at, updated_by, title_id, kind, numbers, keep_up_to_date, source_ids)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, 'movie', '{}', 1, '{}')`)
		if err != nil {
			return err
		}
		defer stItem.Close()
		stSlot, err := tx.Prepare(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, state)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stSlot.Close()
		stAsk, err := tx.Prepare(`INSERT INTO asks (created_at, created_by, updated_at, updated_by, kind, tmdb_id, name, state, asked_by, asked_at, title_id)
			VALUES ('2026-01-01T00:00:00Z', '{"kind":"system"}', '2026-01-01T00:00:00Z', '{"kind":"system"}', 'movie', ?, ?, 'approved', ?, '2026-01-01T00:00:00Z', ?)`)
		if err != nil {
			return err
		}
		defer stAsk.Close()

		for i := 0; i < nTitles; i++ {
			r, err := stTitle.Exec(fmt.Sprintf("Movie %d", i), fmt.Sprintf("movie %d", i))
			if err != nil {
				return err
			}
			tid, _ := r.LastInsertId()
			rv, err := stVer.Exec(tid, pr, lfID)
			if err != nil {
				return err
			}
			vid, _ := rv.LastInsertId()
			ri, err := stItem.Exec(tid)
			if err != nil {
				return err
			}
			iid, _ := ri.LastInsertId()

			state := "in_library"
			if i < nAsks && i >= 5 {
				state = "wanted"
			}
			if _, err := stSlot.Exec(iid, vid, state); err != nil {
				return err
			}
			if i < nAsks {
				if _, err := stAsk.Exec(fmt.Sprintf("tmdb:%d", tid), fmt.Sprintf("Movie %d", i), uid, tid); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Now()
	found, err := database.Select[domain.Ask](ctx, s.Read(), "asks", checkReadySQL)
	dur := time.Since(t0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("BENCH_CHECK_READY nSlots=%d nAsks=%d found=%d dur=%s", nTitles, nAsks, len(found), dur)
	if len(found) != 5 {
		t.Fatalf("found %d ready asks, want 5", len(found))
	}
}
