package health

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// libraryFolders reads every Library folder's path, kind and label, by kind
// and path. The folders belong to mediafiles; this read moves to its service
// when that module has one.
func libraryFolders(ctx context.Context, q database.Lister) ([]DiskView, error) {
	rows, err := q.QueryContext(ctx, "SELECT path, kind, label FROM library_folders WHERE stand_in = 0 AND "+mediafiles.ShownFoldersSQL()+" ORDER BY kind, path")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DiskView
	for rows.Next() {
		var d DiskView
		if err := rows.Scan(&d.Path, &d.Kind, &d.Label); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// sqliteVersion is the SQLite library's version; "" when it cannot be read.
func sqliteVersion(ctx context.Context, q database.Querier) string {
	var v string
	_ = q.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&v)
	return v
}

// kindGap is a protocol some enabled Source gives and whether a Downloader
// that is not removed takes it.
type kindGap struct {
	Protocol string
	Has      bool
}

// downloaderGaps reads, for each protocol the enabled Sources give, whether
// any Downloader takes it.
func downloaderGaps(ctx context.Context, q database.Lister) ([]kindGap, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.protocol, EXISTS (SELECT 1 FROM downloaders d WHERE d.protocol = s.protocol AND d.removed = 0)
		FROM sources s WHERE s.state = 'enabled' GROUP BY s.protocol ORDER BY s.protocol`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kindGap
	for rows.Next() {
		var g kindGap
		if err := rows.Scan(&g.Protocol, &g.Has); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// folderKind is what a Library folder holds, or the newest one's when id is 0.
func folderKind(ctx context.Context, q database.Querier, id int64) (kind string) {
	_ = q.QueryRowContext(ctx, "SELECT kind FROM library_folders WHERE id = ?1 OR ?1 = 0 ORDER BY id DESC LIMIT 1", id).Scan(&kind)
	return kind
}
