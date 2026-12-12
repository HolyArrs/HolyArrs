package subtitles

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// AddBeside adds the languages of each File's subtitle files to its
// media facts, which name only the tracks inside the video. It changes what
// is shown, never what is stored.
func AddBeside(ctx context.Context, q database.Lister, files ...*mediafiles.File) error {
	ids := make([]int64, 0, len(files))
	for _, f := range files {
		ids = append(ids, f.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := q.QueryContext(ctx, `SELECT file_id, language FROM subtitles WHERE state = 'present' AND place = 'beside'
		AND file_id IN (SELECT value FROM json_each(?)) ORDER BY language`, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	beside := map[int64][]string{}
	for rows.Next() {
		var id int64
		var lang string
		if err := rows.Scan(&id, &lang); err != nil {
			return err
		}
		beside[id] = append(beside[id], lang)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range files {
		add := beside[f.ID]
		if len(add) == 0 {
			continue
		}
		var langs []string
		have, _ := f.MediaInfo["subtitle_languages"].([]any)
		for _, v := range have {
			if s, ok := v.(string); ok {
				langs = append(langs, s)
			}
		}
		for _, l := range add {
			if !slices.Contains(langs, l) {
				langs = append(langs, l)
			}
		}
		// A copy: batched reads share the map between views.
		info := maps.Clone(f.MediaInfo)
		if info == nil {
			info = map[string]any{}
		}
		info["subtitle_languages"] = langs
		f.MediaInfo = info
	}
	return nil
}
