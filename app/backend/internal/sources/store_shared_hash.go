package sources

import (
	"context"
	"encoding/json"
)

// storedNames lists the names earlier searches kept for these hashes, and the
// hashes a search already refused for their names.
func (s *Searcher) storedNames(ctx context.Context, hashes map[string][]int) (map[string][]string, map[string]bool) {
	out, before := map[string][]string{}, map[string]bool{}
	want := make([]string, 0, len(hashes))
	for h := range hashes {
		want = append(want, h)
	}
	list, err := json.Marshal(want)
	if err != nil {
		return out, before
	}
	rows, err := s.Store.Read().QueryContext(ctx, `SELECT info_hash, name, instr(COALESCE(verdict, ''), '"rule":"shared_hash"') > 0 FROM releases
		WHERE info_hash IN (SELECT value FROM json_each(?))`, string(list))
	if err != nil {
		return out, before // the names of this search still count
	}
	defer rows.Close()
	for rows.Next() {
		var h, n string
		var refused bool
		if rows.Scan(&h, &n, &refused) == nil {
			out[h] = append(out[h], n)
			before[h] = before[h] || refused
		}
	}
	return out, before
}
