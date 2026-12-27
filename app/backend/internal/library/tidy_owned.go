package library

import (
	"context"
	"path"
	"path/filepath"
	"strings"
)

// tidyOwned is every path in a Library folder the Library keeps a record of,
// by its folded path: Files, present or missing, and the subtitles beside
// them. Tidy moves none of them, in whatever folder they sit.
func tidyOwned(ctx context.Context, db Reader, folderID int64, fold bool) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT f.relative_path FROM files f
		JOIN versions v ON v.id = f.version_id JOIN titles t ON t.id = v.title_id
		WHERE v.library_folder_id = ?1 AND t.state != 'removed' AND f.state IN ('present', 'missing')
		UNION SELECT s.relative_path FROM subtitles s JOIN files f ON f.id = s.file_id
		JOIN versions v ON v.id = f.version_id JOIN titles t ON t.id = v.title_id
		WHERE v.library_folder_id = ?1 AND t.state != 'removed' AND f.state IN ('present', 'missing')
		AND s.place = 'beside' AND s.state = 'present' AND s.relative_path IS NOT NULL`, folderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var rel string
		if err := rows.Scan(&rel); err != nil {
			return nil, err
		}
		out[FolderKey(rel, fold)] = true
	}
	return out, rows.Err()
}

// ownedBases is the names, without extension, of a folder's videos the
// Library has. A file named after one of them stays, also when a second cut
// of the same name moves.
func ownedBases(rel string, videos []string, owned map[string]bool, fold bool) map[string]bool {
	out := map[string]bool{}
	for _, v := range videos {
		if owned[FolderKey(path.Join(rel, v), fold)] {
			out[FolderKey(strings.TrimSuffix(v, filepath.Ext(v)), fold)] = true
		}
	}
	return out
}
