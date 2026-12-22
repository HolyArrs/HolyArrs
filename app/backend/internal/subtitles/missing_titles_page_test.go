package subtitles

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func explainPlanLines(t *testing.T, db database.Lister, query string, args ...any) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN failed: %v\nSQL: %s", err, query)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%d|%d|%s", id, parent, detail))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMissingTitlesPageQueryPlan(t *testing.T) {
	b := subPinSeed(t)
	db := b.f.st.Read()

	cases := []struct {
		name   string
		opts   MissingTitleSearch
		want   []string
		forbid []string
	}{
		{
			name: "unfiltered bounded page streams titles_name without temp b-tree",
			opts: MissingTitleSearch{Limit: 50},
			want: []string{
				"SCAN t USING INDEX titles_name",
				"SEARCH i USING COVERING INDEX items_title (title_id=?)",
				"SEARCH sl USING COVERING INDEX sqlite_autoindex_slots_1 (item_id=?)",
				"SEARCH f USING INDEX sqlite_autoindex_files_1 (version_id=?)",
				"SEARCH s USING INDEX subtitles_file (file_id=? AND state=?)",
			},
			forbid: []string{
				"USE TEMP B-TREE FOR GROUP BY",
				"USE TEMP B-TREE FOR ORDER BY",
			},
		},
		{
			name: "single title deep-link drives from titles primary key",
			opts: MissingTitleSearch{TitleID: b.show, Limit: 1},
			want: []string{
				"SEARCH t USING INTEGER PRIMARY KEY (rowid=?)",
				"SEARCH i USING COVERING INDEX items_title (title_id=?)",
				"SEARCH sl USING COVERING INDEX sqlite_autoindex_slots_1 (item_id=?)",
				"SEARCH f USING INDEX sqlite_autoindex_files_1 (version_id=?)",
				"SEARCH s USING INDEX subtitles_file (file_id=? AND state=?)",
			},
			forbid: []string{
				"SCAN t",
				"USE TEMP B-TREE FOR GROUP BY",
				"USE TEMP B-TREE FOR ORDER BY",
			},
		},
		{
			name: "search query drives from title_search FTS5 and titles primary key",
			opts: MissingTitleSearch{Query: "Movie", Limit: 50},
			want: []string{
				"title_search VIRTUAL TABLE INDEX",
				"SEARCH t USING INTEGER PRIMARY KEY (rowid=?)",
				"SEARCH i USING COVERING INDEX items_title (title_id=?)",
				"SEARCH sl USING COVERING INDEX sqlite_autoindex_slots_1 (item_id=?)",
				"SEARCH f USING INDEX sqlite_autoindex_files_1 (version_id=?)",
				"SEARCH s USING INDEX subtitles_file (file_id=? AND state=?)",
			},
			forbid: []string{
				"SCAN t USING",
				"SCAN s",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, args, empty, err := missingTitlesPageQuery(tc.opts)
			if err != nil || empty {
				t.Fatalf("missingTitlesPageQuery(%+v): empty=%v err=%v", tc.opts, empty, err)
			}
			plan := explainPlanLines(t, db, q, args...)
			joined := strings.Join(plan, "\n")
			t.Logf("plan:\n%s", joined)
			for _, w := range tc.want {
				if !strings.Contains(joined, w) {
					t.Errorf("plan missing %q:\n%s", w, joined)
				}
			}
			for _, f := range tc.forbid {
				if strings.Contains(joined, f) {
					t.Errorf("plan unexpectedly contains %q:\n%s", f, joined)
				}
			}
		})
	}
}

func TestMissingTitlesPageLimitOrder(t *testing.T) {
	b := subPinSeed(t)
	ctx := context.Background()
	db := b.f.st.Read()

	all, err := MissingTitles(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	page, err := MissingTitlesPage(ctx, db, MissingTitleSearch{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 10 {
		t.Fatalf("len(page) = %d, want 10", len(page))
	}
	for i := range page {
		if page[i] != all[i] {
			t.Fatalf("page[%d] = %+v, want %+v", i, page[i], all[i])
		}
	}
}

func TestMissingSubtitlesOmitTitles(t *testing.T) {
	f := newFix(t)
	ts := database.FormatTime(now())
	for _, id := range []int64{f.movieFile, f.ep1File} {
		subPinExec(t, f.st, `INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, origin, state)
			VALUES (?, ?, ?, ?, ?, 'es', 'wish', 'fetched', 'wanted')`, ts, sysActor, ts, sysActor, id)
	}
	subPinExec(t, f.st, "UPDATE titles SET custom_name = name WHERE id = ?", f.show)

	h := NewHandlers(f.st, nil, &Service{Store: f.st})
	h.Metadata = spanishNames{metadata.Lab()}
	m := http.NewServeMux()
	h.Routes(m)

	req := httptest.NewRequest("GET", "/api/v1/subtitles/missing?omit_titles=1&limit=10", nil)
	req.Header.Set("X-HolyArrs-Language", "es")
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, hasTitles := raw["titles"]; hasTitles {
		t.Fatalf("omit_titles=1 unexpectedly included titles: %s", rec.Body.String())
	}
	var body struct {
		Missing []MissingRow `json:"missing"`
		Total   int          `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 2 || len(body.Missing) != 2 {
		t.Fatalf("got total=%d len=%d, want 2", body.Total, len(body.Missing))
	}
	if body.Missing[0].Title != "Quiet Harbour" || body.Missing[1].Title != "Título 101" {
		t.Fatalf("localized titles = [%q, %q], want [Quiet Harbour, Título 101]", body.Missing[0].Title, body.Missing[1].Title)
	}
}

func TestMissingSubtitlesTitlesOnly(t *testing.T) {
	f := newFix(t)
	ts := database.FormatTime(now())
	for _, row := range []struct {
		fileID int64
		lang   string
	}{
		{f.movieFile, "es"},
		{f.ep1File, "es"},
		{f.ep1File, "de"},
	} {
		subPinExec(t, f.st, `INSERT INTO subtitles (created_at, created_by, updated_at, updated_by, file_id, language, place, origin, state)
			VALUES (?, ?, ?, ?, ?, ?, 'wish', 'fetched', 'wanted')`, ts, sysActor, ts, sysActor, row.fileID, row.lang)
	}
	subPinExec(t, f.st, "UPDATE titles SET custom_name = name WHERE id = ?", f.show)

	h := NewHandlers(f.st, nil, &Service{Store: f.st})
	h.Metadata = spanishNames{metadata.Lab()}
	m := http.NewServeMux()
	h.Routes(m)

	get := func(path, langHeader string, wantCode int) []MissingTitle {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		if langHeader != "" {
			req.Header.Set("X-HolyArrs-Language", langHeader)
		}
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("%s: status %d, want %d: %s", path, rec.Code, wantCode, rec.Body.String())
		}
		if wantCode != http.StatusOK {
			return nil
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if _, hasMissing := raw["missing"]; hasMissing {
			t.Fatalf("%s: unexpected missing key: %s", path, rec.Body.String())
		}
		if _, hasTotal := raw["total"]; hasTotal {
			t.Fatalf("%s: unexpected total key: %s", path, rec.Body.String())
		}
		if strings.TrimSpace(string(raw["titles"])) == "null" {
			t.Fatalf("%s: titles is null, want array", path)
		}
		var titles []MissingTitle
		if err := json.Unmarshal(raw["titles"], &titles); err != nil {
			t.Fatal(err)
		}
		return titles
	}

	// Default localized list.
	all := get("/api/v1/subtitles/missing?titles_only=1", "es", http.StatusOK)
	if len(all) != 2 || all[0].Name != "Quiet Harbour" || all[0].Count != 2 || all[1].Name != "Título 101" || all[1].Count != 1 {
		t.Fatalf("all = %+v", all)
	}
	// Search by prefix.
	found := get("/api/v1/subtitles/missing?titles_only=1&q=lant", "en", http.StatusOK)
	if len(found) != 1 || found[0].ID != f.movie || found[0].Name != "The Lantern" {
		t.Fatalf("q=lant: %+v", found)
	}
	// Kind and language filters.
	deOnly := get("/api/v1/subtitles/missing?titles_only=1&kind=episode&language=de", "en", http.StatusOK)
	if len(deOnly) != 1 || deOnly[0].ID != f.show || deOnly[0].Count != 1 {
		t.Fatalf("deOnly = %+v", deOnly)
	}
	// Deep-link single title lookup.
	one := get(fmt.Sprintf("/api/v1/subtitles/missing?titles_only=1&title=%d", f.movie), "es", http.StatusOK)
	if len(one) != 1 || one[0].ID != f.movie || one[0].Name != "Título 101" {
		t.Fatalf("one = %+v", one)
	}
	// Punctuation-only query returns empty array.
	if empty := get("/api/v1/subtitles/missing?titles_only=1&q=---", "en", http.StatusOK); len(empty) != 0 {
		t.Fatalf("punctuation q: %+v", empty)
	}
	// Limit bounds results.
	if lim := get("/api/v1/subtitles/missing?titles_only=1&limit=1", "en", http.StatusOK); len(lim) != 1 {
		t.Fatalf("limit=1: %+v", lim)
	}
	// Overlong query returns 400.
	get("/api/v1/subtitles/missing?titles_only=1&q="+strings.Repeat("a", 257), "en", http.StatusBadRequest)
}
