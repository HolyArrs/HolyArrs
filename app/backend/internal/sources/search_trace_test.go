package sources

import (
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestRefusedTraceData_BoundsAndSorting(t *testing.T) {
	s10 := 10
	s42 := 42
	all := []found{
		{src: domain.Source{Name: "Source B"}, item: Item{Title: "Low.Score.1080p", Size: 2000, Seeders: &s10}},
		{src: domain.Source{Name: "Source A"}, item: Item{Title: "High.Score.2160p", Size: 9000, Seeders: &s42}},
		{src: domain.Source{Name: "Source C"}, item: Item{Title: "Mid.Score.1080p", Size: 4000, Seeders: &s10}},
	}
	ids := []int64{101, 102, 103}
	vs := []mediafiles.Verdict{
		{Points: 40, Reasons: []mediafiles.Reason{{Effect: "fail", Detail: "Below minimum quality"}}},
		{Points: 82, Reasons: []mediafiles.Reason{{Effect: "fail", Detail: "Too large"}, {Effect: "add", Detail: "HDR bonus"}}},
		{Points: 65, Reasons: []mediafiles.Reason{{Effect: "fail", Detail: "Below minimum quality"}}},
	}

	if got := refusedTraceData(all, ids, vs, "no downloader"); got != nil {
		t.Fatalf("expected nil when blocked, got %+v", got)
	}

	got := refusedTraceData(all, ids, vs, "")
	if got["found"] != 3 {
		t.Fatalf("found = %v, want 3", got["found"])
	}
	reasons, ok := got["reject_summary"].([]traceRejectCount)
	if !ok || len(reasons) != 2 {
		t.Fatalf("reject_summary = %#v, want 2 items", got["reject_summary"])
	}
	if reasons[0].Reason != "Below minimum quality" || reasons[0].Count != 2 {
		t.Fatalf("top reason = %+v, want Below minimum quality x2", reasons[0])
	}
	cands, ok := got["candidates"].([]traceCandidate)
	if !ok || len(cands) != 3 {
		t.Fatalf("candidates = %#v, want 3 items", got["candidates"])
	}
	if cands[0].Title != "High.Score.2160p" || cands[0].ReleaseID != 102 || cands[0].Source != "Source A" {
		t.Fatalf("top candidate = %+v", cands[0])
	}
	if len(cands[1].Reasons) != 1 || cands[1].Reasons[0] != "Below minimum quality" {
		t.Fatalf("expected only fail reasons, got %+v", cands[1].Reasons)
	}
}
