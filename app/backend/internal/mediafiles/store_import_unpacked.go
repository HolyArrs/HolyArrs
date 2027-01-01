package mediafiles

import (
	"context"
	"database/sql"
)

// LeftIn lists, per download, the files whose path holds part that an import
// of it left for a person: videos no episode fits, and songs whose track could
// not be told or that share a name with another. A file placed since, by hand
// too, is left out.
func LeftIn(ctx context.Context, db *sql.DB, downloadIDs []int64, part string) (map[int64][]string, error) {
	out := map[int64][]string{}
	if len(downloadIDs) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT i.download_id, json_extract(st.value, '$.source_file')
		FROM imports i, json_each(i.plan) st
		WHERE i.download_id IN (SELECT value FROM json_each(?1))
		AND instr(json_extract(st.value, '$.source_file'), ?2) > 0
		AND (json_extract(st.value, '$.unmatched') = 1 OR i.kind = 'tracks' AND (json_extract(st.value, '$.unread') = 1
			OR json_extract(st.value, '$.method') = 'skip' AND json_array_length(st.value, '$.target_slot_ids') > 0))
		AND NOT EXISTS (SELECT 1 FROM imports j, json_each(j.result) r WHERE j.id >= i.id
			AND json_extract(r.value, '$.source_file') = json_extract(st.value, '$.source_file')
			AND json_extract(r.value, '$.outcome') = 'placed')
		ORDER BY 1, 2`, slotList(downloadIDs), part)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var src string
		if err := rows.Scan(&id, &src); err != nil {
			return nil, err
		}
		out[id] = append(out[id], src)
	}
	return out, rows.Err()
}
