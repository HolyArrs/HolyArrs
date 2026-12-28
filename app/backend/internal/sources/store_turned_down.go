package sources

import (
	"context"
	"database/sql"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// refusedContent says a failed download was ended for what it held, or by a
// person, so its name stays refused on every protocol. SABnzbd translates its
// reasons: one not known here counts as a failed transfer, and the other
// download's files get the same fake and dangerous checks.
func refusedContent(why string) bool {
	for _, p := range []string{"fake files", "dangerous files", "marked failed", "the Downloader says Marked bad", "the Downloader says Deleted in NZBGet by hand"} {
		if strings.HasPrefix(why, p) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(why), "unwanted ext")
}

// turnedDownNamesSQL prefixes the partial-index predicate (releases_turned_down)
// so SQLite reads only turned-down rows instead of scanning every Release.
const turnedDownNamesSQL = `SELECT name, COALESCE(info_hash, ''), protocol, COALESCE(json_extract(verdict, '$.turned_down_reason'), '') FROM releases
	WHERE ` + turnedDownList + `
	AND ((state = 'turned_down' AND EXISTS (SELECT 1 FROM json_each(COALESCE(json_extract(verdict, '$.turned_down_slot_ids'), matched_slot_ids))
		WHERE value = ?))
	OR (json_extract(verdict, '$.turned_down_slot_ids') IS NOT NULL AND EXISTS (SELECT 1 FROM json_each(json_extract(verdict, '$.turned_down_slot_ids')) WHERE value = ?)))`

// turnedDownNamesBatchSQL fetches turned-down release rows for many Slots in
// one scan of the releases_turned_down partial index. Deduplication happens in
// Go because SELECT DISTINCT pushes SQLite 3.46 off the partial index.
const turnedDownNamesBatchSQL = `SELECT CAST(j.value AS INTEGER), r.id, r.name, COALESCE(r.info_hash, ''), r.protocol, COALESCE(json_extract(r.verdict, '$.turned_down_reason'), '')
	FROM releases r
	JOIN json_each(COALESCE(json_extract(r.verdict, '$.turned_down_slot_ids'), r.matched_slot_ids, '[]')) j
	WHERE (r.state = 'turned_down' OR json_extract(r.verdict, '$.turned_down_slot_ids') IS NOT NULL)
	AND CAST(j.value AS INTEGER) IN (SELECT value FROM json_each(?))`

func appendTurnedDownKey(out []string, name, hash, protocol, why string) []string {
	if why, failed := strings.CutPrefix(why, "the download failed: "); failed && !refusedContent(why) {
		name = mediafiles.FailedOn(protocol, name)
	}
	out = append(out, name)
	if hash != "" {
		out = append(out, hash)
	}
	return out
}

// turnedDownNames lists the names and info hashes of Releases turned down
// for the Slot, whole or for it alone. One whose download failed counts for
// its own protocol only, unless what it held was refused (refusedContent).
func turnedDownNames(ctx context.Context, db *sql.DB, slotID int64) ([]string, error) {
	rows, err := db.QueryContext(ctx, turnedDownNamesSQL, slotID, slotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n, h, protocol, why string
		if err := rows.Scan(&n, &h, &protocol, &why); err != nil {
			return nil, err
		}
		out = appendTurnedDownKey(out, n, h, protocol, why)
	}
	return out, rows.Err()
}

// turnedDownNamesForSlots lists the names and info hashes turned down for each
// requested Slot in a single query.
func turnedDownNamesForSlots(ctx context.Context, db *sql.DB, slotIDs []int64) (map[int64][]string, error) {
	out := make(map[int64][]string, len(slotIDs))
	if len(slotIDs) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, turnedDownNamesBatchSQL, jsonText(slotIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := make(map[[2]int64]bool)
	for rows.Next() {
		var slotID, releaseID int64
		var n, h, protocol, why string
		if err := rows.Scan(&slotID, &releaseID, &n, &h, &protocol, &why); err != nil {
			return nil, err
		}
		k := [2]int64{slotID, releaseID}
		if seen[k] {
			continue
		}
		seen[k] = true
		out[slotID] = appendTurnedDownKey(out[slotID], n, h, protocol, why)
	}
	return out, rows.Err()
}
