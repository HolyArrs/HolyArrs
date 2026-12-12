package subtitles

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Source is one subtitle a copy has now: a track inside the video or a file
// beside it. The copy's details name where each language comes from.
type Source struct {
	Language        string `json:"language"`
	Place           string `json:"place"`  // built_in or beside
	Origin          string `json:"origin"` // found, fetched or by_hand
	Site            string `json:"site,omitempty"`
	Codec           string `json:"codec,omitempty"`
	Forced          bool   `json:"forced"`
	HearingImpaired bool   `json:"hearing_impaired"`
}

// AddPresent adds each File's present subtitles to its media facts, which
// name only the tracks inside the video: their languages join
// subtitle_languages, and subtitle_sources lists them all. It changes what is
// shown, never what is stored.
func AddPresent(ctx context.Context, q database.Lister, files ...*mediafiles.File) error {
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
	rows, err := q.QueryContext(ctx, `SELECT file_id, language, place, origin, COALESCE(site_name, ''), COALESCE(codec, ''), forced, hearing_impaired
		FROM subtitles WHERE state = 'present' AND place IN ('built_in', 'beside') AND file_id IN (SELECT value FROM json_each(?))
		ORDER BY file_id, place = 'beside', language, forced, hearing_impaired, id`, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	found := map[int64][]Source{}
	for rows.Next() {
		var id int64
		var s Source
		if err := rows.Scan(&id, &s.Language, &s.Place, &s.Origin, &s.Site, &s.Codec, &s.Forced, &s.HearingImpaired); err != nil {
			return err
		}
		found[id] = append(found[id], s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range files {
		src := found[f.ID]
		if len(src) == 0 {
			continue
		}
		var langs []string
		have, _ := f.MediaInfo["subtitle_languages"].([]any)
		for _, v := range have {
			if s, ok := v.(string); ok && s != "" && !slices.Contains(langs, s) {
				langs = append(langs, s)
			}
		}
		for _, s := range src {
			if !slices.Contains(langs, s.Language) {
				langs = append(langs, s.Language)
			}
		}
		// A copy: batched reads share the map between views.
		info := maps.Clone(f.MediaInfo)
		if info == nil {
			info = map[string]any{}
		}
		info["subtitle_languages"], info["subtitle_sources"] = langs, src
		f.MediaInfo = info
	}
	return nil
}
