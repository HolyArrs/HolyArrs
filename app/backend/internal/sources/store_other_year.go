package sources

import (
	"context"
	"database/sql"
	"unicode/utf8"
)

type sourceNameKey struct {
	sourceID int64
	name     string
}

const foundByOtherYearBatchSQL = `SELECT DISTINCT name FROM releases
	WHERE source_id = ? AND name IN (SELECT value FROM json_each(?))
	AND json_extract(parsed, '$.` + otherYearKey + `') = 1`

// foundByOtherYearBatch checks all candidates in one query per source using
// releases_source_name, falling back to single-row lookups for non-UTF-8 names.
func foundByOtherYearBatch(ctx context.Context, db *sql.DB, all []found) map[sourceNameKey]bool {
	hits := map[sourceNameKey]bool{}
	bySource := map[int64][]string{}
	seen := map[sourceNameKey]bool{}
	for _, f := range all {
		if f.item.OtherYear {
			continue
		}
		k := sourceNameKey{sourceID: f.src.ID, name: f.item.Title}
		if seen[k] {
			continue
		}
		seen[k] = true
		if !utf8.ValidString(f.item.Title) {
			if foundByOtherYear(ctx, db, f.src.ID, f.item.Title) {
				hits[k] = true
			}
			continue
		}
		bySource[f.src.ID] = append(bySource[f.src.ID], f.item.Title)
	}
	for srcID, names := range bySource {
		rows, err := db.QueryContext(ctx, foundByOtherYearBatchSQL, srcID, jsonText(names))
		if err != nil {
			for _, name := range names {
				if foundByOtherYear(ctx, db, srcID, name) {
					hits[sourceNameKey{sourceID: srcID, name: name}] = true
				}
			}
			continue
		}
		for rows.Next() {
			var name string
			if rows.Scan(&name) == nil {
				hits[sourceNameKey{sourceID: srcID, name: name}] = true
			}
		}
		_ = rows.Close()
		if rows.Err() != nil {
			for _, name := range names {
				if !hits[sourceNameKey{sourceID: srcID, name: name}] && foundByOtherYear(ctx, db, srcID, name) {
					hits[sourceNameKey{sourceID: srcID, name: name}] = true
				}
			}
		}
	}
	return hits
}
