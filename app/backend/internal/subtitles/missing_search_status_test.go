package subtitles

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
)

func TestMissingSubtitleSearchActiveIDs(t *testing.T) {
	f := newFix(t)
	ctx := context.Background()
	q := jobs.New(f.st, jobs.Options{})
	later := time.Now().UTC().Add(time.Hour)

	var ids []int64
	for i := 1; i <= 205; i++ {
		id, _, err := q.EnqueueAt(ctx, KindSearch, &database.Subject{Type: "file", ID: int64(i)}, nil, "sub:"+strconv.Itoa(i), database.System, later)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := q.Cancel(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}

	m := http.NewServeMux()
	NewHandlers(f.st, nil, &Service{Store: f.st}).Routes(m)

	// active_only=1 recovers all active subtitle_search jobs (>200), excluding cancelled.
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/subtitles/missing?active_only=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET active_only status = %d: %s", rec.Code, rec.Body.String())
	}
	var activeResp struct {
		ActiveJobIDs []int64 `json:"active_job_ids"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &activeResp); err != nil {
		t.Fatal(err)
	}
	if len(activeResp.ActiveJobIDs) != 204 {
		t.Fatalf("active_only active_job_ids len = %d, want 204", len(activeResp.ActiveJobIDs))
	}
	if activeResp.ActiveJobIDs[0] != ids[1] {
		t.Fatalf("first active job id = %d, want %d", activeResp.ActiveJobIDs[0], ids[1])
	}

	// Normal GET /api/v1/subtitles/missing also includes active_job_ids.
	rec = httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/subtitles/missing?titles=0", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET missing status = %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		ActiveJobIDs []int64 `json:"active_job_ids"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.ActiveJobIDs) != 204 {
		t.Fatalf("list active_job_ids len = %d, want 204", len(listResp.ActiveJobIDs))
	}
}
