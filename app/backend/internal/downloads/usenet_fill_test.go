package downloads

import (
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func fillSettings() settings {
	return settings{fillBelow: 5, fillKBps: 10, fillMinutes: 30 * time.Minute, fillPercent: 20, fillPerHour: 2}
}

func TestFillReasonNeedsTheWholeWindow(t *testing.T) {
	w, m := setup(t)
	d, j := domain.Download{ID: 7}, Job{State: StateDownloading, Size: 1 << 30}
	if m.fillReason(fillSettings(), d, j) != "" {
		t.Fatal("moved on first sight")
	}
	w.advance(29 * time.Minute)
	if m.fillReason(fillSettings(), d, j) != "" {
		t.Fatal("moved before the window ended")
	}
	w.advance(2 * time.Minute)
	if r := m.fillReason(fillSettings(), d, j); !strings.Contains(r, "slower than 10 KB/s") {
		t.Fatalf("reason %q", r)
	}
}

func TestFillReasonSparesFastAndFarAlong(t *testing.T) {
	w, m := setup(t)
	st := fillSettings()
	d, j := domain.Download{ID: 7}, Job{State: StateDownloading, Size: 1 << 30}
	m.fillReason(st, d, j)
	w.advance(time.Hour)
	j.Progress = 0.1 // 100 MB in an hour is well over 10 KB/s
	if r := m.fillReason(st, d, j); r != "" {
		t.Fatalf("moved a fast torrent: %q", r)
	}
	j.Progress = 0.5
	if r := m.fillReason(st, domain.Download{ID: 8}, j); r != "" {
		t.Fatalf("moved a torrent past the cutoff: %q", r)
	}
}

func TestFillRoomCountsTheLastHour(t *testing.T) {
	w, m := setup(t)
	m.fillMoved()
	m.fillMoved()
	if n := m.fillRoom(2); n != 0 {
		t.Fatalf("room %d", n)
	}
	w.advance(61 * time.Minute)
	if n := m.fillRoom(2); n != 2 {
		t.Fatalf("room %d after an hour", n)
	}
}

func TestUsenetFillProblem(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	ok := DownloaderSettings{UsenetFillBelow: f(5), UsenetFillKBps: f(10), UsenetFillMinutes: f(30), UsenetFillPercent: f(20), UsenetFillPerHour: f(6)}
	if p := usenetFillProblem(ok); p != "" {
		t.Fatal(p)
	}
	if p := usenetFillProblem(DownloaderSettings{}); p != "" {
		t.Fatalf("off is valid: %s", p)
	}
	bad := ok
	bad.UsenetFillMinutes = f(1)
	if usenetFillProblem(bad) == "" {
		t.Fatal("accepted a 1 minute window")
	}
	bad = ok
	bad.UsenetFillPerHour = f(0)
	if usenetFillProblem(bad) == "" {
		t.Fatal("accepted no moves per hour while on")
	}
}
