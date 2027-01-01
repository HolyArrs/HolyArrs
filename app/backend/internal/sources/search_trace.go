package sources

import (
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	maxTraceRejectReasons = 6
	maxTraceCandidates    = 8
)

type traceRejectCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type traceCandidate struct {
	ReleaseID int64    `json:"release_id,omitempty"`
	Title     string   `json:"title"`
	Source    string   `json:"source,omitempty"`
	SizeBytes int64    `json:"size_bytes,omitempty"`
	Seeders   *int     `json:"seeders,omitempty"`
	Score     int      `json:"score"`
	Reasons   []string `json:"reasons,omitempty"`
}

// refusedTraceData records the count of found releases plus a bounded summary
// of reject reasons and closest skipped candidates for the lifecycle trace.
// No URLs, links, or credentials are included.
func refusedTraceData(all []found, ids []int64, vs []mediafiles.Verdict, blocked string) map[string]any {
	if blocked != "" {
		return nil
	}
	data := map[string]any{"found": len(all)}
	if len(all) == 0 || len(vs) == 0 {
		return data
	}

	reasonCounts := make(map[string]int)
	cands := make([]traceCandidate, 0, min(len(all), 16))
	n := min(len(all), len(vs))
	for i := range n {
		v := vs[i]
		reasons := traceFailReasons(v.Reasons)
		for _, r := range reasons {
			reasonCounts[r]++
		}
		var relID int64
		if i < len(ids) {
			relID = ids[i]
		}
		cands = append(cands, traceCandidate{
			ReleaseID: relID,
			Title:     all[i].item.Title,
			Source:    all[i].src.Name,
			SizeBytes: all[i].item.Size,
			Seeders:   all[i].item.Seeders,
			Score:     v.Points,
			Reasons:   reasons,
		})
	}

	if len(reasonCounts) > 0 {
		summary := make([]traceRejectCount, 0, len(reasonCounts))
		for r, c := range reasonCounts {
			summary = append(summary, traceRejectCount{Reason: r, Count: c})
		}
		slices.SortFunc(summary, func(a, b traceRejectCount) int {
			if a.Count != b.Count {
				return b.Count - a.Count
			}
			return strings.Compare(a.Reason, b.Reason)
		})
		if len(summary) > maxTraceRejectReasons {
			summary = summary[:maxTraceRejectReasons]
		}
		data["reject_summary"] = summary
	}

	if len(cands) > 0 {
		slices.SortFunc(cands, func(a, b traceCandidate) int {
			if a.Score != b.Score {
				return b.Score - a.Score
			}
			return strings.Compare(a.Title, b.Title)
		})
		if len(cands) > maxTraceCandidates {
			cands = cands[:maxTraceCandidates]
		}
		data["candidates"] = cands
	}
	return data
}

func traceFailReasons(rs []mediafiles.Reason) []string {
	out := make([]string, 0, 2)
	for _, r := range rs {
		if r.Effect != "fail" {
			continue
		}
		text := strings.TrimSpace(r.Detail)
		if text == "" {
			text = strings.TrimSpace(r.Rule)
		}
		if text != "" && !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}
