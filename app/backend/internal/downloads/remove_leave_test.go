package downloads

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// laterChecks runs what the next syncs do about removals and clears.
func laterChecks(w *world, m *Manager) {
	for range 3 {
		w.advance(2 * time.Hour)
		m.retryRemovals(context.Background())
		m.retryClears(context.Background())
	}
}

func waits(t *testing.T, m *Manager, id int64) (removal *int64, clearAt *string) {
	t.Helper()
	if err := m.Store.Read().QueryRow("SELECT removal_pending, clear_retry_at FROM downloads WHERE id = ?", id).Scan(&removal, &clearAt); err != nil {
		t.Fatal(err)
	}
	return removal, clearAt
}

// #3360: Leave it there stays left, at the next checks too, whatever the
// download was doing and whatever was already waiting for it.
func TestRemoveLeaveItThereAtLaterChecks(t *testing.T) {
	for _, row := range []string{
		`state = 'downloading'`,
		`state = 'seeding'`,
		`state = 'finished'`,
		`state = 'failed'`,
		`state = 'finished', removal_pending = 3`,
	} {
		t.Run(row, func(t *testing.T) {
			w, m, id, eng := seededDownload(t, "qbittorrent", `{}`, Job{Detail: "uploading", Ratio: 2})
			if err := execSQL(w, `UPDATE downloads SET `+row); err != nil {
				t.Fatal(err)
			}
			if err := m.Remove(context.Background(), id, RemoveChoice{InClient: InClientLeave, DeleteFiles: true}, luis, "luis"); err != nil {
				t.Fatal(err)
			}
			laterChecks(w, m)
			if r, c := waits(t, m, id); len(eng.removed) != 0 || r != nil || c != nil {
				t.Fatalf("removed %v, waiting %v %v", eng.removed, r, c)
			}
			err := m.Remove(context.Background(), id, RemoveChoice{InClient: InClientRemove}, luis, "luis")
			if !errors.Is(err, ErrNotActive) {
				t.Fatalf("asked again: %v", err)
			}
		})
	}
}

// Removing without the files still works when the Downloader answers only later.
func TestRemoveKeepingFilesRetriedLater(t *testing.T) {
	w, m, id, se := seededDownload(t, "qbittorrent", `{}`, Job{Detail: "uploading"})
	eng := &diskEngine{seedEngine: se, fail: errors.New("down")}
	m.Engine = func(domain.Downloader) (Engine, error) { return eng, nil }
	if err := m.Remove(context.Background(), id, RemoveChoice{}, luis, "luis"); err != nil {
		t.Fatal(err)
	}
	eng.fail = nil
	laterChecks(w, m)
	if len(se.removed) != 1 || se.removed[0] != hash+"|keep" {
		t.Fatalf("removed %v", se.removed)
	}
}

// A Usenet job still waiting to be cleared after its import takes its files
// with it; a person who keeps them ends that wait too.
func TestRemoveLeaveEndsWaitingClear(t *testing.T) {
	for _, in := range []string{InClientLeave, "", InClientRemove} {
		t.Run("choice "+in, func(t *testing.T) {
			w, m, id, eng := seededDownload(t, "sabnzbd", `{}`, Job{})
			if err := execSQL(w, `UPDATE downloaders SET protocol = 'usenet', after_import = 'leave', clear_finished = 1`); err != nil {
				t.Fatal(err)
			}
			if err := execSQL(w, `UPDATE downloads SET state = 'finished', clear_retry_at = '2000-01-01T00:00:00Z', clear_tries = 1`); err != nil {
				t.Fatal(err)
			}
			m.Forget(w.download(t, id).DownloaderID)
			if err := m.Remove(context.Background(), id, RemoveChoice{InClient: in}, luis, "luis"); err != nil {
				t.Fatal(err)
			}
			asked := len(eng.removed)
			laterChecks(w, m)
			// A leftover video imported by hand asks for the clear again.
			m.ClearFinished(context.Background(), id)
			_, c := waits(t, m, id)
			switch in {
			case InClientRemove: // removed with files at once, as before
				if asked != 1 || eng.removed[0] != hash+"|files" {
					t.Fatalf("removed %v", eng.removed)
				}
			case InClientLeave:
				if len(eng.removed) != 0 || c != nil {
					t.Fatalf("removed %v, clear waits %v", eng.removed, c)
				}
			default: // keep files
				if len(eng.removed) != 1 || eng.removed[0] != hash+"|keep" || c != nil {
					t.Fatalf("removed %v, clear waits %v", eng.removed, c)
				}
			}
		})
	}
}
