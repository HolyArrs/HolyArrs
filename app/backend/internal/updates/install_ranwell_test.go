package updates_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/updates"
)

func TestNeverRanWell(t *testing.T) {
	copied := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	after, before := copied.Add(time.Hour), copied.Add(-time.Hour)
	left := func(chosen bool, at time.Time) updates.LaunchStatus {
		return updates.LaunchStatus{Left: "1.3.0", Chosen: chosen, RollbackAt: &at}
	}
	ran := func(version string, at time.Time) any { return map[string]any{"version": version, "at": at} }
	for name, c := range map[string]struct {
		status updates.LaunchStatus
		ran    any
		want   bool
	}{
		"never ran":                   {left(false, after), nil, true},
		"only an older one ran":       {left(false, after), ran("1.2.0", before), true},
		"the left one ran":            {left(false, after), ran("1.3.0", before), false},
		"something ran since":         {left(false, after), ran("1.2.5", after), false},
		"the owner chose":             {left(true, after), nil, false},
		"left before the copy":        {left(false, before), nil, false},
		"never went back":             {updates.LaunchStatus{}, nil, false},
		"the record cannot be read":   {left(false, after), "junk", false},
		"left at the moment of copy":  {left(false, copied), nil, true},
		"old status without the time": {updates.LaunchStatus{Left: "1.3.0"}, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			v := newVolume(t)
			v.set("status.json", c.status)
			if c.ran != nil {
				v.set("ran-well.json", c.ran)
			}
			if got := updates.NeverRanWell(v.cfg, copied); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestHealthyStartIsRecorded(t *testing.T) {
	v := newVolume(t)
	t.Setenv("HOLYARRS_FROM_VOLUME", "1")
	v.set("status.json", map[string]any{"left": "1.2.0", "rollback_at": time.Now().Add(time.Hour)})
	copied := time.Now().Add(-time.Hour)
	if !updates.NeverRanWell(v.cfg, copied) {
		t.Fatal("nothing ran yet")
	}
	updates.StartRun(v.cfg, "1.2.0", time.Hour, nil).MarkHealthy()
	if updates.NeverRanWell(v.cfg, copied) {
		t.Fatal("a version that ran well must be remembered")
	}
}

// The image's version has no trial, but its good start counts too.
func TestImageStartIsRecorded(t *testing.T) {
	v := newVolume(t)
	t.Setenv("HOLYARRS_FROM_VOLUME", "")
	v.set("status.json", map[string]any{"left": "1.2.0", "rollback_at": time.Now().Add(time.Hour)})
	copied := time.Now().Add(-time.Hour)
	updates.StartRun(v.cfg, "1.1.4", time.Hour, nil).Ready(time.Millisecond, nil)
	for deadline := time.Now().Add(10 * time.Second); updates.NeverRanWell(v.cfg, copied); {
		if time.Now().After(deadline) {
			t.Fatal("the image's good start was not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A version that had run well and then fails a start does not get the data
// put back without asking, as long as there is a backup to ask with.
func TestLaunchKeepsDataOfAVersionThatRanWell(t *testing.T) {
	for name, c := range map[string]struct {
		ran, backup, chosen bool
		want                string
	}{
		"never ran":             {false, true, false, "before"},
		"ran well":              {true, true, false, "newer"},
		"ran well, no backup":   {true, false, false, "before"},
		"ran well, owner chose": {true, true, true, "before"},
	} {
		t.Run(name, func(t *testing.T) {
			v := newVolume(t)
			in := v.install("1.2.0", "migrating program")
			in.Migrates = true
			v.set("current.json", in)
			writeFile(t, filepath.Join(v.cfg, database.MainFile), "newer")
			writeFile(t, v.app(filepath.Join("dbcopy", database.MainFile)), "before")
			writeFile(t, v.app(filepath.Join("dbcopy", "for")), "1.2.0")
			if c.backup {
				writeFile(t, filepath.Join(v.cfg, "backups", "main-pre-update-0001-to-0002-20261116T120000.000Z.db"), "x")
			}
			if c.ran {
				v.set("ran-well.json", map[string]any{"version": "1.2.0", "at": v.now})
			}
			l := v.launcher()
			if _, ok := l.Pick(); !ok {
				t.Fatal("first start should run")
			}
			if c.chosen {
				v.set("go-back.json", updates.Installed{Version: "1.2.0"})
			}
			if _, ok := l.Pick(); ok {
				t.Fatal("second start of a migrating release should go back")
			}
			b, _ := os.ReadFile(filepath.Join(v.cfg, database.MainFile))
			if string(b) != c.want {
				t.Fatalf("database is %q, want %q", b, c.want)
			}
		})
	}
}
