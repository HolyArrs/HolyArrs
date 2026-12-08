package sources

import (
	"context"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// With automatic downloads off a search lists the Release and chooses nothing;
// switched on again, the same search chooses it.
func TestSearch_AutoDownloadsOffChoosesNothing(t *testing.T) {
	lf := &liveFeed{}
	lf.set(feedOf(item(web1080, time.Now().Add(-time.Hour), 10, "")))
	f := seed(t, lf.url(t))
	setSetting(t, f, SettingAutoDownloads, "false")
	chosen := 0
	sr := &Searcher{Store: f.s, OnChosen: func(context.Context, int64, int64) { chosen++ }}
	runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, nil)
	sl := slotState(t, f)
	if got := relByName(t, f, web1080); chosen != 0 || got.State != "passed_over" {
		t.Fatalf("chosen %d release %s", chosen, got.State)
	}
	if sl.State != mediafiles.SlotWanted || sl.LastReason == nil || *sl.LastReason != autoOffWhy {
		t.Fatalf("slot %s %v", sl.State, sl.LastReason)
	}
	setSetting(t, f, SettingAutoDownloads, "true")
	runKind(t, f, sr, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slotID}, nil)
	if sl := slotState(t, f); sl.State != mediafiles.SlotChosen || chosen != 1 {
		t.Fatalf("slot %s chosen %d", sl.State, chosen)
	}
}
