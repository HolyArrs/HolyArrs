package updates_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/updates"
)

func TestNeverBegan(t *testing.T) {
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
				v.set("began.json", c.ran)
			}
			if got := updates.NeverBegan(v.cfg, copied); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestBeganWorkIsRecorded(t *testing.T) {
	v := newVolume(t)
	v.set("status.json", map[string]any{"left": "1.2.0", "rollback_at": time.Now().Add(time.Hour)})
	copied := time.Now().Add(-time.Hour)
	if !updates.NeverBegan(v.cfg, copied) {
		t.Fatal("nothing began yet")
	}
	// The image's own version, which has no trial, counts too.
	updates.StartRun(v.cfg, "1.1.4", time.Hour, nil).Began()
	if updates.NeverBegan(v.cfg, copied) {
		t.Fatal("work that began must be remembered")
	}
	var none *updates.Run
	none.Began()
}

// A version that had begun its work and then fails a start does not get the
// data put back without asking, as long as there is a backup to ask with.
// Neither does an older one once a later version has worked on the data.
func TestLaunchKeepsDataThatMayBeNewer(t *testing.T) {
	for name, c := range map[string]struct {
		ran, backup, chosen bool
		want                string
	}{
		"never ran":          {false, true, false, "before"},
		"began":              {true, true, false, "newer"},
		"began, no backup":   {true, false, false, "before"},
		"a later one began":  {true, true, false, "newer"},
		"began, owner chose": {true, true, true, "before"},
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
				who := "1.2.0"
				if name == "a later one began" {
					who = "1.3.0"
				}
				v.set("began.json", map[string]any{"version": who, "at": time.Now().Add(time.Minute)})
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
