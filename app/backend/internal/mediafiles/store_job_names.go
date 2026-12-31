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
}

// String is the name in one line, for the log.
func (n SubjectName) String() string {
	switch {
	case n.Episode != "":
		return n.Title + " " + n.Episode
	case n.Album != "":
		return n.Title + " · " + n.Album
	}
	return n.Title
}

// SubjectNames names the Titles, Slots and Parts among subjects in one read.
// Other subjects, and those no longer in the Library, are left out.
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
			SELECT json_extract(value, '$.type'), json_extract(value, '$.id') FROM json_each(?))
		SELECT w.type, w.id, t.id, t.name, COALESCE(p.kind, ''), COALESCE(p.name, ''), COALESCE(p.number, 0), COALESCE(i.kind, ''), COALESCE(i.numbers, '{}')
		FROM want w
		LEFT JOIN slots s ON w.type = 'slot' AND s.id = w.id
		LEFT JOIN items i ON i.id = s.item_id
		LEFT JOIN parts p ON p.id = CASE w.type WHEN 'part' THEN w.id ELSE i.part_id END
		JOIN titles t ON t.id = CASE w.type WHEN 'title' THEN w.id ELSE COALESCE(i.title_id, p.title_id) END`, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sub database.Subject
		var n SubjectName
		var partKind, partName, itemKind, numbers string
		var season int
		if err := rows.Scan(&sub.Type, &sub.ID, &n.TitleID, &n.Title, &partKind, &partName, &season, &itemKind, &numbers); err != nil {
			return nil, err
		}
		switch {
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
