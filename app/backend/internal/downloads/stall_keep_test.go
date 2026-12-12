package downloads

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

func TestRemoveStalledOffLeavesTheTorrent(t *testing.T) {
	for _, dead := range []bool{false, true} {
		w, m := setup(t)
		letChange(t, m)
		// No migration seeds this row; a save inserts it.
		if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by) VALUES ('links', ?, 'false', '', '{}', '', '{}')", SettingRemoveStalled)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		id := grabbed(t, w, m)
		d := w.download(t, id)
		if dead {
			m.failDead(context.Background(), w.downloader(t, d.DownloaderID), d, "stuck on metadata for 1 hour", m.settings(context.Background()))
		} else {
			w.clock = w.clock.Add(25 * time.Hour)
			_, _ = m.SyncOnce(context.Background())
		}
		if got := w.download(t, id); got.State != "failed" {
			t.Fatalf("dead %v: %s", dead, got.State)
		}
		if len(w.fake.deleted) != 0 {
			t.Fatalf("dead %v: removed %v", dead, w.fake.deleted)
		}
	}
}

func TestKeepTagIsNeverFailedForStalling(t *testing.T) {
	w, m := setup(t)
	letChange(t, m)
	id := grabbed(t, w, m)
	w.fake.set(hash, map[string]any{"tags": "other, HolyArrs-Keep"})
	_, _ = m.SyncOnce(context.Background())
	w.clock = w.clock.Add(100 * time.Hour)
	_, _ = m.SyncOnce(context.Background())
	if d := w.download(t, id); d.State != "stalled" || len(w.fake.deleted) != 0 {
		t.Fatalf("%s, removed %v", d.State, w.fake.deleted)
	}
}
