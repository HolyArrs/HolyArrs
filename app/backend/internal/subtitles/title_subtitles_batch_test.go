package subtitles

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func explainSubtitlePlan(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN %q: %v", query, err)
	}
	defer rows.Close()
	var details []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return details
}

func TestTitleSubtitlesBatchQueryPlans(t *testing.T) {
	t.Parallel()
	f := newFix(t)
	db := f.st.Read()

	fileDetails := explainSubtitlePlan(t, db, titleSubtitleFilesSQL, "[1,2,3]")
	filePlan := strings.Join(fileDetails, " | ")
	if !strings.Contains(filePlan, "SEARCH f USING INTEGER PRIMARY KEY") {
		t.Errorf("titleSubtitleFilesSQL: expected PK search on files, got: %s", filePlan)
	}
	if strings.Contains(filePlan, "SCAN f") {
		t.Errorf("titleSubtitleFilesSQL: unexpected full scan on files: %s", filePlan)
	}

	subDetails := explainSubtitlePlan(t, db, "SELECT * FROM subtitles WHERE "+listForManyWhere, "[1,2,3]")
	subPlan := strings.Join(subDetails, " | ")
	if !strings.Contains(subPlan, "subtitles_file") {
		t.Errorf("listForManyWhere: expected subtitles_file index, got: %s", subPlan)
	}
	if strings.Contains(subPlan, "SCAN subtitles") {
		t.Errorf("listForManyWhere: unexpected full scan on subtitles: %s", subPlan)
	}
}

func TestTitleSubtitlesBatchParity(t *testing.T) {
	t.Parallel()
	b := subPinSeed(t)
	ctx := context.Background()
	db := b.f.st.Read()

	// Layer title, version, and single-episode wishes to verify precedence.
	if err := SetWish(ctx, b.f.st, b.show, 0, 0, []Want{{Language: "fr"}}, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := SetWish(ctx, b.f.st, b.show, b.showVer, 0, []Want{{Language: "de"}}, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if err := SetWish(ctx, b.f.st, b.show, 0, b.epItem[0], []Want{{Language: "es", Forced: true}}, false, domain.System); err != nil {
		t.Fatal(err)
	}

	m := http.NewServeMux()
	NewHandlers(b.f.st, nil, &Service{Store: b.f.st}).Routes(m)

	getResp := func() struct {
		Wishes []Wish     `json:"wishes"`
		Files  []FileView `json:"files"`
	} {
		t.Helper()
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/api/v1/titles/%d/subtitles", b.show), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET titles/%d/subtitles: %d %s", b.show, rec.Code, rec.Body.String())
		}
		var out struct {
			Wishes []Wish     `json:"wishes"`
			Files  []FileView `json:"files"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := getResp()
	ids, err := FilesOf(ctx, db, b.show, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != len(ids) {
		t.Fatalf("file count: got %d want %d", len(got.Files), len(ids))
	}

	byFile := make(map[int64]FileView, len(got.Files))
	for i, fv := range got.Files {
		if i > 0 && fv.FileID <= got.Files[i-1].FileID {
			t.Fatalf("files not sorted by file_id: %d after %d", fv.FileID, got.Files[i-1].FileID)
		}
		if fv.Subtitles == nil {
			t.Fatalf("file %d has nil subtitles slice", fv.FileID)
		}
		byFile[fv.FileID] = fv
	}

	// Check exact parity against WishFor and ListFor across representative present episodes.
	for _, idx := range []int{0, 1, 2, 10, 50, len(b.epFile) - 1} {
		fid := b.epFile[idx]
		if fid == 0 {
			continue
		}
		if b.epState[idx] != "present" {
			if _, ok := byFile[fid]; ok {
				t.Fatalf("non-present file %d (state %s) should not appear in response", fid, b.epState[idx])
			}
			continue
		}
		fv, ok := byFile[fid]
		if !ok {
			t.Fatalf("missing file %d (ep %d) in response", fid, idx+1)
		}
		wantWish, err := WishFor(ctx, db, b.show, fv.VersionID, fv.ItemID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fv.Wish, wantWish) {
			t.Errorf("file %d wish mismatch: got %+v want %+v", fid, fv.Wish, wantWish)
		}
		wantSubs, err := ListFor(ctx, db, fid)
		if err != nil {
			t.Fatal(err)
		}
		wantJSON, _ := json.Marshal(wantSubs)
		gotJSON, _ := json.Marshal(fv.Subtitles)
		if string(gotJSON) != string(wantJSON) {
			t.Errorf("file %d subtitles mismatch:\n got: %s\nwant: %s", fid, gotJSON, wantJSON)
		}
	}

	// Verify SearchShows=false yields FromOff for every file.
	st := ReadSettings(ctx, db)
	st.SearchShows = false
	if err := SaveSettings(ctx, b.f.st, st, domain.System); err != nil {
		t.Fatal(err)
	}
	off := getResp()
	for _, fv := range off.Files {
		if fv.Wish.From != FromOff || len(fv.Wish.Wants) != 0 {
			t.Fatalf("expected FromOff for file %d, got %+v", fv.FileID, fv.Wish)
		}
	}
}
