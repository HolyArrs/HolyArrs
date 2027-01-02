package arrapi

import (
	"net/http"
	"sort"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func (h *handler) readarrBookFiles(w http.ResponseWriter, r *http.Request) {
	bookID := atoi64(query(r, "bookId"))
	authorID := atoi64(query(r, "authorId"))
	rows, err := mediafiles.ReadarrBookFiles(r.Context(), h.Store.Read(), bookID, authorID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, f := range rows {
		out = append(out, map[string]any{
			"id":        f.ID,
			"bookId":    f.BookID,
			"authorId":  f.AuthorID,
			"path":      f.Path,
			"size":      f.Size,
			"dateAdded": utc(f.Added),
			"quality":   map[string]any{"quality": map[string]any{"id": 1, "name": f.Format}},
			"mediaInfo": map[string]any{},
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) readarrWanted(cutoff bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pg := pagingOf(r)
		rows, err := mediafiles.ReadarrBooks(r.Context(), h.Store.Read(), 0, 0, "")
		if err != nil {
			internalError(w, err)
			return
		}
		var filtered []mediafiles.ReadarrBookRow
		for _, row := range rows {
			if pg.kept && !row.Monitored {
				continue
			}
			if cutoff {
				if !row.CutoffUnmet {
					continue
				}
			} else if !row.Missing {
				continue
			}
			filtered = append(filtered, row)
		}
		sortKey := query(r, "sortKey")
		if sortKey == "" {
			sortKey = "releaseDate"
		}
		sort.Slice(filtered, func(i, j int) bool {
			var less bool
			if strings.EqualFold(sortKey, "title") {
				less = strings.ToLower(filtered[i].Title) < strings.ToLower(filtered[j].Title)
			} else {
				less = filtered[i].ReleaseDate < filtered[j].ReleaseDate
			}
			if !pg.asc {
				return !less
			}
			return less
		})
		total := len(filtered)
		start := min((pg.page-1)*pg.size, total)
		end := min(start+pg.size, total)
		records := make([]readarrBook, 0, end-start)
		for _, row := range filtered[start:end] {
			records = append(records, readarrBookOf(row))
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"page":          pg.page,
			"pageSize":      pg.size,
			"sortKey":       sortKey,
			"sortDirection": pg.word,
			"totalRecords":  total,
			"records":       records,
		})
	}
}

func (h *handler) readarrHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pg := pagingOf(r)
	if query(r, "pageSize") == "" {
		pg.size = 10
	}
	books, err := mediafiles.ReadarrBooks(ctx, h.Store.Read(), 0, 0, "")
	if err != nil {
		internalError(w, err)
		return
	}
	byID := map[int64]mediafiles.ReadarrBookRow{}
	for _, b := range books {
		byID[b.ID] = b
	}
	filterBook := atoi64(query(r, "bookId"))
	keys := make([]string, 0, len(historyKinds))
	for k := range historyKinds {
		keys = append(keys, k)
	}
	events, err := h.Store.TitleEventsOfKinds(ctx, keys, historyMax)
	if err != nil {
		internalError(w, err)
		return
	}
	var all []map[string]any
	for _, ev := range events {
		et := historyKinds[ev.Kind]
		if et == "" || ev.TitleID == nil {
			continue
		}
		if et == "fileRenamed" {
			et = "bookFileRenamed"
		}
		b, ok := byID[*ev.TitleID]
		if !ok {
			continue
		}
		if filterBook > 0 && b.ID != filterBook {
			continue
		}
		sourceTitle, _ := ev.Data["release"].(string)
		if sourceTitle == "" {
			sourceTitle = b.Title
		}
		data := ev.Data
		if data == nil {
			data = map[string]any{}
		}
		row := map[string]any{
			"id":          ev.ID,
			"bookId":      b.ID,
			"authorId":    b.AuthorID,
			"sourceTitle": sourceTitle,
			"date":        utc(ev.At),
			"eventType":   et,
			"data":        data,
			"book":        readarrBookOf(b),
		}
		all = append(all, row)
	}
	total := len(all)
	start := min((pg.page-1)*pg.size, total)
	end := min(start+pg.size, total)
	records := all[start:end]
	if records == nil {
		records = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"page":          pg.page,
		"pageSize":      pg.size,
		"sortKey":       "date",
		"sortDirection": pg.word,
		"totalRecords":  total,
		"records":       records,
	})
}
