package sources

import (
	"context"
	"encoding/json"
)

// storedNames lists the names earlier searches kept for these hashes.
func (s *Searcher) storedNames(ctx context.Context, hashes map[string][]int) map[string][]string {
	out := map[string][]string{}
	want := make([]string, 0, len(hashes))
	for h := range hashes {
		want = append(want, h)
	}
	list, err := json.Marshal(want)
	if err != nil {
		return out
	}
	rows, err := s.Store.Read().QueryContext(ctx, `SELECT DISTINCT info_hash, name FROM releases
		WHERE info_hash IN (SELECT value FROM json_each(?))`, string(list))
	if err != nil {
		return out // the names of this search still count
	}
	defer rows.Close()
	for rows.Next() {
		var h, n string
		if rows.Scan(&h, &n) == nil {
			out[h] = append(out[h], n)
		}
	}
	return out
}
