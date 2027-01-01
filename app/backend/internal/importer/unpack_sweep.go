package importer

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// sweepUnpacks removes the unpacks nothing needs any more (see unneededUnpacks),
// in a download's folder or one below it. A folder is looked through when a
// download with it is done with, and once after a start, so an unused app leaves
// the disk asleep.
func (im *Importer) sweepUnpacks(ctx context.Context) error {
	gone, err := unneededUnpacks(ctx, im.Store.Read())
	if err != nil {
		return err
	}
	// The unpack names to look for, by the folder to look in.
	want := map[string]map[string]int64{}
	for id, root := range gone {
		if !im.unpackGone[id] {
			if want[root] == nil {
				want[root] = map[string]int64{}
			}
			want[root][unpackName(id)] = id
		}
	}
	found := map[string]int64{}
	later := map[int64]bool{} // not looked at or not removed: tried again
	for root, names := range want {
		ents, err := os.ReadDir(root)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			for _, id := range names {
				later[id] = true
			}
		}
		for _, e := range ents {
			// A link is never a folder here, so nothing is reached through one.
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(root, e.Name())
			if id, ok := names[e.Name()]; ok {
				found[p] = id
				continue
			}
			inside, _ := os.ReadDir(p)
			for _, in := range inside {
				if id, ok := names[in.Name()]; ok && in.IsDir() {
					found[filepath.Join(p, in.Name())] = id
				}
			}
		}
	}
	if len(found) > 0 {
		// Imports, by hand too, read an unpack under this lock. A long copy
		// holds it: the next call tries again.
		wait, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		unlock, err := im.Store.LockFilesCtx(wait)
		if errors.Is(err, context.DeadlineExceeded) {
			return nil
		} else if err != nil {
			return err
		}
		defer unlock()
		// A Slot may have taken a download up again meanwhile.
		still, err := unneededUnpacks(ctx, im.Store.Read())
		if err != nil {
			return err
		}
		for dir, id := range found {
			if _, ok := still[id]; !ok {
				delete(gone, id)
			} else if _, busy := unpacking.Load(id); busy {
				later[id] = true
			} else if err := os.RemoveAll(dir); err != nil {
				log.Printf("importer: removing the unpack %s: %v", dir, err)
				later[id] = true
			}
		}
	}
	im.unpackGone = map[int64]bool{}
	for id := range gone {
		if !later[id] {
			im.unpackGone[id] = true
		}
	}
	return nil
}

// unneededUnpacks lists the downloads whose unpack nothing needs, each with our
// path of its folder: no Slot waits on it, and it has ended, or it is finished
// and no file of it is left for a person to place for a title still there.
// A Downloader with a link pair is left out: its Library links may point into
// an unpack.
func unneededUnpacks(ctx context.Context, db *sql.DB) (map[int64]string, error) {
	dls, err := database.Select[domain.Downloader](ctx, db, "downloaders", "1 = 1")
	if err != nil {
		return nil, err
	}
	maps := map[int64][]domain.PathMap{}
	for _, dr := range dls {
		if !domain.HasLinkPair(dr.PathMap) {
			maps[dr.ID] = dr.PathMap
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT d.id, d.downloader_id, d.save_path,
		d.state IN ('finished', 'seeding') AND EXISTS (SELECT 1 FROM json_each(d.slot_ids) j JOIN slots s ON s.id = j.value WHERE s.state != 'removed')
		FROM downloads d WHERE d.state IN ('finished', 'seeding', 'cleaned', 'vanished', 'failed') AND d.save_path != ''
		AND NOT EXISTS (SELECT 1 FROM slots s WHERE s.active_download_id = d.id AND s.state IN ('downloading', 'stalled', 'importing', 'needs_a_decision', 'searching'))`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	gone := map[int64]string{}
	var finished []int64
	for rows.Next() {
		var id, downloader int64
		var path string
		var live bool
		if err := rows.Scan(&id, &downloader, &path, &live); err != nil {
			return nil, err
		}
		pm, ok := maps[downloader]
		if !ok {
			continue
		}
		if root, ok := domain.MapPath(path, pm); ok {
			gone[id] = filepath.Clean(root)
			if live {
				finished = append(finished, id)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	left, err := mediafiles.UnmatchedWaiting(ctx, db, finished)
	if err != nil {
		return nil, err
	}
	for id := range left {
		delete(gone, id)
	}
	return gone, nil
}
