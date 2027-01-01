package downloads

import (
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles"
)

func TestBuildTitleTrace_ScoringBlockedAndRedaction(t *testing.T) {
	now := time.Date(2026, 12, 22, 2, 14, 0, 0, time.UTC)
	es := []database.Event{
		{
			At:      now,
			Kind:    sources.EventSearchDone,
			Summary: "Checked 3 sources",
			Data: map[string]any{
				"found":        float64(14),
				"sources":      []any{map[string]any{"id": float64(1), "name": "Source A", "why": "paused"}},
				"sources_note": "1 source waiting",
				"reject_summary": []any{
					map[string]any{"reason": "Below minimum quality", "count": float64(8)},
				},
				"candidates": []any{
					map[string]any{"title": "Show.S01E02.1080p", "source": "Source A", "size_bytes": float64(3200), "seeders": float64(42), "score": float64(68)},
				},
			},
		},
		{
			At:      now.Add(-time.Hour),
			Kind:    domain.EventAskMade,
			Summary: "Alex asked for this movie",
		},
	}

	admin := buildTitleTrace(3, 11, es, true)
	if admin.Verdict.Stage != traceStageScoring || admin.Verdict.Status != traceStateBlocked {
		t.Fatalf("admin verdict = %+v, want scoring/blocked", admin.Verdict)
	}
	if len(admin.Steps) != 7 {
		t.Fatalf("steps = %d, want 7", len(admin.Steps))
	}
	if len(admin.Steps[1].Sources) != 1 || admin.Steps[1].Note != "1 source waiting" {
		t.Fatalf("admin search step missing sources/note: %+v", admin.Steps[1])
	}
	if len(admin.Steps[2].RejectSummary) != 1 || len(admin.Steps[2].Candidates) != 1 {
		t.Fatalf("admin scoring step missing reject_summary/candidates: %+v", admin.Steps[2])
	}
	if len(admin.Actions) == 0 {
		t.Fatalf("expected admin actions on scoring block")
	}

	member := buildTitleTrace(3, 11, es, false)
	if member.Verdict.Stage != traceStageScoring || member.Verdict.Status != traceStateBlocked {
		t.Fatalf("member verdict = %+v, want scoring/blocked", member.Verdict)
	}
	if len(member.Steps[1].Sources) != 0 || member.Steps[1].Note != "" {
		t.Fatalf("member search step leaked admin fields: %+v", member.Steps[1])
	}
	if len(member.Steps[2].RejectSummary) != 0 || len(member.Steps[2].Candidates) != 0 {
		t.Fatalf("member scoring step leaked candidates/reasons: %+v", member.Steps[2])
	}
	if len(member.Actions) != 0 {
		t.Fatalf("member should not receive admin actions: %+v", member.Actions)
	}
	if member.Steps[0].Summary != "Requested and added" {
		t.Fatalf("member request summary leaked: %q", member.Steps[0].Summary)
	}
}

func TestBuildTitleTrace_LiveSpacePauseAndStalled(t *testing.T) {
	pausedAt := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	paused := buildTitleTraceWithLive(9, 0, nil, &liveDownloadState{
		ID:          42,
		State:       "paused",
		Progress:    0.98,
		StateReason: "needs 6.4 GB free",
		PausedAt:    &pausedAt,
	}, true)
	if paused.Verdict.Stage != traceStageDownload || paused.Verdict.Status != traceStateBlocked {
		t.Fatalf("space pause verdict = %+v, want download/blocked", paused.Verdict)
	}
	if paused.Steps[3].Note != "needs 6.4 GB free" {
		t.Fatalf("expected admin space note, got %q", paused.Steps[3].Note)
	}
	if len(paused.Actions) == 0 || paused.Actions[0].Href != "/settings/storage" {
		t.Fatalf("expected storage action first, got %+v", paused.Actions)
	}

	stalledMember := buildTitleTraceWithLive(9, 0, nil, &liveDownloadState{
		ID:          42,
		State:       "stalled",
		Progress:    0.55,
		StateReason: "internal tracker error",
	}, false)
	if stalledMember.Verdict.Stage != traceStageDownload || stalledMember.Verdict.Status != traceStateWarn {
		t.Fatalf("stalled verdict = %+v, want download/warn", stalledMember.Verdict)
	}
	if stalledMember.Steps[3].Note != "" {
		t.Fatalf("member stalled note leaked: %q", stalledMember.Steps[3].Note)
	}
}

func TestBuildTitleTrace_ImportAndSubtitlesAndDone(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	blockedImport := buildTitleTrace(1, 0, []database.Event{
		{At: now, Kind: domain.EventNeedsDecision, Summary: "Year mismatch"},
	}, true)
	if blockedImport.Verdict.Stage != traceStageDownload || blockedImport.Verdict.Status != traceStateBlocked {
		t.Fatalf("import decision verdict = %+v, want download/blocked", blockedImport.Verdict)
	}
	if blockedImport.Steps[3].Note != "Year mismatch" {
		t.Fatalf("expected admin note, got %q", blockedImport.Steps[3].Note)
	}

	warnSubs := buildTitleTrace(1, 0, []database.Event{
		{At: now, Kind: domain.EventMediaRefreshed, Summary: "Plex notified"},
		{At: now, Kind: subtitles.EventNoneGood, Summary: "No matching English subtitle"},
		{At: now, Kind: "import_done", Summary: "Imported file"},
		{At: now, Kind: "download_done", Summary: "Downloaded"},
		{At: now, Kind: sources.EventReleaseChosen, Summary: "Picked 1080p"},
		{At: now, Kind: sources.EventSearchDone, Data: map[string]any{"found": float64(5)}},
		{At: now, Kind: domain.EventTitleAdded, Summary: "Added"},
	}, false)
	if warnSubs.Verdict.Stage != traceStageSubtitles || warnSubs.Verdict.Status != traceStateWarn {
		t.Fatalf("subtitle warn verdict = %+v, want subtitles/warn", warnSubs.Verdict)
	}
	if warnSubs.Steps[5].Note != "" {
		t.Fatalf("member subtitle note leaked: %q", warnSubs.Steps[5].Note)
	}

	done := buildTitleTrace(1, 0, []database.Event{
		{At: now, Kind: domain.EventMediaRefreshed, Summary: "Plex notified"},
		{At: now, Kind: subtitles.EventSaved, Summary: "Saved English subtitle"},
		{At: now, Kind: "import_done", Summary: "Imported file"},
		{At: now, Kind: "download_done", Summary: "Downloaded"},
		{At: now, Kind: sources.EventReleaseChosen, Summary: "Picked 1080p"},
		{At: now, Kind: sources.EventSearchDone, Data: map[string]any{"found": float64(5)}},
		{At: now, Kind: domain.EventTitleAdded, Summary: "Added"},
	}, true)
	if done.Verdict.Status != traceStateDone || done.Verdict.Headline != "Landed and ready" {
		t.Fatalf("done verdict = %+v, want done/Landed and ready", done.Verdict)
	}
}
