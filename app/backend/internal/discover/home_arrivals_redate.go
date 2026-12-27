package discover

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// homeRedateBetterCopies gives each row the time its item first arrived: a
// better copy of an episode or movie you already had replaces the file, not
// the arrival, so it is not new on Just arrived and keeps its place in the
// row however old the copy gets.
func homeRedateBetterCopies(ctx context.Context, db *sql.DB, rows []homeArrivalRow) ([]homeArrivalRow, error) {
	var titles, items []int64
	seenTitle, seenItem := map[int64]bool{}, map[int64]bool{}
	for _, r := range rows {
		if !seenTitle[r.TitleID] {
			seenTitle[r.TitleID] = true
			titles = append(titles, r.TitleID)
		}
		if !seenItem[r.ItemID] {
			seenItem[r.ItemID] = true
			items = append(items, r.ItemID)
		}
	}
	if len(items) == 0 {
		return rows, nil
	}
	first, err := mediafiles.FirstArrivals(ctx, db, titles, items)
	if err != nil {
		return nil, err
	}
	moved := false
	for i, r := range rows {
		if at, ok := first[r.ItemID]; ok && at < r.At {
			rows[i].At, moved = at, true
		}
	}
	if moved {
		// Newest first again; ties keep the query's order.
		slices.SortStableFunc(rows, func(a, b homeArrivalRow) int { return strings.Compare(b.At, a.At) })
	}
	return rows, nil
}
