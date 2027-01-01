package mediafiles

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// SubjectName says what a Job works on: a Title, with the season ("S02"), the
// episode ("S02E03") or the album.
type SubjectName struct {
	TitleID int64
	Title   string
	Episode string
	Album   string
	// Version is the copy the subject belongs to; Versions counts the Title's.
	Version  string
	Versions int
}

// String is the name in one line, for the log.
func (n SubjectName) String() string {
	out := n.Title
	if n.Episode != "" {
		out += " " + n.Episode
	}
	if n.Album != "" {
		out += " · " + n.Album
	}
	if n.Versions > 1 && n.Version != "" {
		out += " · " + n.Version
	}
	return out
}

// SubjectNames names the Titles, Parts, Slots and files among subjects in one
// read. A file that holds several items is named by its Title alone. Other
// subjects, and those no longer in the Library, are left out.
func SubjectNames(ctx context.Context, q database.Lister, subjects []database.Subject) (map[database.Subject]SubjectName, error) {
	out := make(map[database.Subject]SubjectName, len(subjects))
	if len(subjects) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(subjects)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `WITH want(type, id) AS (
			SELECT json_extract(value, '$.type'), json_extract(value, '$.id') FROM json_each(?)),
		held(type, id, version_id, slot_ids) AS (
			SELECT w.type, w.id, NULL, json_array(w.id) FROM want w WHERE w.type = 'slot'
			UNION ALL SELECT w.type, w.id, f.version_id, f.slot_ids FROM want w JOIN files f ON f.id = w.id WHERE w.type = 'file')
		SELECT w.type, w.id, t.id, t.name, COALESCE(p.kind, ''), COALESCE(p.name, ''), COALESCE(p.number, 0), COALESCE(i.kind, ''), COALESCE(i.numbers, '{}'),
			COALESCE(json_array_length(h.slot_ids), 0), COALESCE(v.label, ''), (SELECT count(*) FROM versions WHERE title_id = t.id)
		FROM want w
		LEFT JOIN held h ON h.type = w.type AND h.id = w.id
		LEFT JOIN slots s ON s.id = json_extract(h.slot_ids, '$[0]')
		LEFT JOIN items i ON i.id = s.item_id
		LEFT JOIN parts p ON p.id = CASE w.type WHEN 'part' THEN w.id ELSE i.part_id END
		LEFT JOIN versions v ON v.id = COALESCE(s.version_id, h.version_id)
		JOIN titles t ON t.id = CASE w.type WHEN 'title' THEN w.id ELSE COALESCE(i.title_id, p.title_id, v.title_id) END`, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sub database.Subject
		var n SubjectName
		var partKind, partName, itemKind, numbers string
		var season, items int
		if err := rows.Scan(&sub.Type, &sub.ID, &n.TitleID, &n.Title, &partKind, &partName, &season, &itemKind, &numbers, &items, &n.Version, &n.Versions); err != nil {
			return nil, err
		}
		switch {
		case items > 1:
		case itemKind == "episode":
			var it Item
			if err := json.Unmarshal([]byte(numbers), &it.Numbers); err != nil {
				return nil, err
			}
			n.Episode = RefOf(it).Label()
		case partKind == "season":
			n.Episode = fmt.Sprintf("S%02d", season)
		case partKind == "album":
			n.Album = partName
		}
		out[sub] = n
	}
	return out, rows.Err()
}
