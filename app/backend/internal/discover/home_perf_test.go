package discover

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

func TestHomeComingSoonAndArrivalsPerf(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	const nTitles = 15000

	err = s.Write(ctx, func(tx *sql.Tx) error {
		var pr int64
		if err := tx.QueryRow("SELECT id FROM pick_rules ORDER BY id LIMIT 1").Scan(&pr); err != nil {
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
		stTitle, err := tx.Prepare(`INSERT INTO titles (created_at, created_by, updated_at, updated_by, kind, gate_driver, name, sort_name, aliases, source_ids, metadata_source, new_parts_policy, release_gate, music_types, why_added, artwork, status, state, keep_up_to_date, digital_date)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', 'movie', 'none', ?, ?, '[]', '{}', 'tmdb', 'all', 'released', '[]', 'by_hand', '[]', 'released', 'active', 1, ?)`)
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
		stFile, err := tx.Prepare(`INSERT INTO files (created_at, created_by, updated_at, updated_by, version_id, relative_path, size, added_at, quality, languages, media_info, origin, placed_by, role, state)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, ?, 1000, ?, '{}', '[]', '{}', 'imported', 'copy', 'main', 'present')`)
		if err != nil {
			return err
		}
		defer stFile.Close()
		stSlot, err := tx.Prepare(`INSERT INTO slots (created_at, created_by, updated_at, updated_by, item_id, version_id, file_id, state)
			VALUES ('2026-01-01T00:00:00Z', 'system', '2026-01-01T00:00:00Z', 'system', ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stSlot.Close()

		for i := 0; i < nTitles; i++ {
			var dig any
			if i < 20 {
				dig = "2026-06-10"
			} else if i < 500 {
				dig = "2025-01-01"
			}
			r, err := stTitle.Exec(fmt.Sprintf("Movie %d", i), fmt.Sprintf("movie %d", i), dig)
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
			var fid any
			state := "in_library"
			if i < 20 {
				state = "wanted"
			} else {
				added := now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)
				rf, err := stFile.Exec(vid, fmt.Sprintf("m%d.mkv", i), added)
				if err != nil {
					return err
				}
				f64, _ := rf.LastInsertId()
				fid = f64
			}
			if _, err := stSlot.Exec(iid, vid, fid, state); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Now()
	soon, err := homeComingSoon(ctx, s.Read(), "t.state = 'active'", nil, now)
	soonDur := time.Since(t0)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Now()
	arr, err := homeArrivals(ctx, s.Read(), "t.state = 'active'", nil, now)
	arrDur := time.Since(t1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("BENCH_HOME n=%d soon=%d (%s) arrivals=%d (%s)", nTitles, len(soon), soonDur, len(arr), arrDur)
	if len(soon) == 0 || len(arr) == 0 {
		t.Fatalf("unexpected empty results: soon=%d arr=%d", len(soon), len(arr))
	}
}
