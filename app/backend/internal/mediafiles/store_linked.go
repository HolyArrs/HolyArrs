package mediafiles

import (
	"context"
	"path/filepath"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// LinkedPaths lists the full paths of every file known in the Versions that
// got a link to a download's file inside says yes to. It goes by the path the
// import linked to, not by the download: a cross-seed, another Downloader or a
// later grab can hold the same files. All files of those Versions count, also
// ones marked missing or that fill no Slot any more, since a rename or a match
// by hand changes the path the import wrote down.
func LinkedPaths(ctx context.Context, db database.Lister, inside func(source string) bool) ([]string, error) {
	versions, err := linkedVersions(ctx, db, inside)
	if err != nil || len(versions) == 0 {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT lf.path, f.relative_path FROM files f JOIN versions v ON v.id = f.version_id
		JOIN library_folders lf ON lf.id = v.library_folder_id
		WHERE f.state IN ('present', 'missing') AND f.version_id IN (SELECT value FROM json_each(?))`, idsJSON(versions))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var root, rel string
		if err := rows.Scan(&root, &rel); err != nil {
			return nil, err
		}
		out = append(out, filepath.Join(root, filepath.FromSlash(rel)))
	}
	return out, rows.Err()
}

// linkedVersions lists the Versions an import placed such a link for. Only
// imports that placed links are read, so without any this costs next to nothing.
func linkedVersions(ctx context.Context, db database.Lister, inside func(source string) bool) ([]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT json_extract(p.value, '$.source_file'), s.version_id
		FROM imports i, json_each(i.plan) p, json_each(p.value, '$.target_slot_ids') t JOIN slots s ON s.id = t.value
		WHERE instr(i.result, '"linked":true') > 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var source string
		var version int64
		if err := rows.Scan(&source, &version); err != nil {
			return nil, err
		}
		if inside(source) {
			out = append(out, version)
		}
	}
	return out, rows.Err()
}
