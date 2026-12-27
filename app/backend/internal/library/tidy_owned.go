package library

import (
	"context"
	"path"
	"path/filepath"
	"strconv"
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

// keptMovies is the movies the Library has a video of in one folder. Any
// other copy, part, trailer or sample of them stays beside it.
type keptMovies struct{ names, bases map[string]bool }

func keptIn(rel string, owned map[string]bool, fold bool) keptMovies {
	k := keptMovies{map[string]bool{}, map[string]bool{}}
	dir := path.Dir(path.Join(FolderKey(rel, fold), "x"))
	for p := range owned {
		if path.Dir(p) != dir || !videoExt[strings.ToLower(path.Ext(p))] {
			continue
		}
		base := strings.TrimSuffix(path.Base(p), path.Ext(p))
		k.bases[strings.ToLower(base)] = true
		if key := movieKey(base); key != "" {
			k.names[key] = true
		}
	}
	return k
}

// holds says the video called name belongs to one of these movies.
func (k keptMovies) holds(name string) bool {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if k.names[movieKey(base)] {
		return true
	}
	if !MovieExtra(name) && !isExtraVideo(name) {
		return false
	}
	low := strings.ToLower(base)
	for b := range k.bases {
		if strings.HasPrefix(low, b+"-") || strings.HasPrefix(low, b+".") || strings.HasPrefix(low, b+" ") {
			return true
		}
	}
	return false
}

// movieKey is the title and year in a file name, or "" with no year.
func movieKey(base string) string {
	name, year := FolderName(base)
	if year == 0 {
		return ""
	}
	return strings.ToLower(strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '.' || r == '_' }), " ")) + "|" + strconv.Itoa(year)
}
