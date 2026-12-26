package migrate

import (
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A Source that is here keeps its seeding goal. When the old app's goal is
// another one, the line says it was not brought over, in the preview too.
func TestImportSaysSeedGoalOfKeptSourceIsNotChanged(t *testing.T) {
	const note = "; its seeding goal is not changed"
	ratio, other, minutes := 2.0, 1.0, 60
	goal := &domain.SourceSeedGoal{Ratio: &ratio, Minutes: &minutes}
	indexer := func(key, name, url string, g *domain.SourceSeedGoal) Item {
		return Item{Key: "source:" + key, Name: name, Source: &SourcePlan{Format: "torznab", Protocol: "torrent", URL: url, Priority: 25, SeedGoal: g}}
	}
	for _, have := range []struct {
		name    string
		goal    *domain.SourceSeedGoal
		differs bool
	}{
		{"no goal", nil, true},
		{"another ratio", &domain.SourceSeedGoal{Ratio: &other, Minutes: &minutes}, true},
		{"no time", &domain.SourceSeedGoal{Ratio: &ratio}, true},
		{"the same goal", goal, false},
		{"the same, with the pack time written out", &domain.SourceSeedGoal{Ratio: &ratio, Minutes: &minutes, PackMinutes: &minutes}, false},
	} {
		t.Run(have.name, func(t *testing.T) {
			l := newMoveLab(t)
			first := indexer("site", "Site", "https://site.example/api", have.goal)
			if got, why := alreadyRun(t, l).one(GroupSources, first); got != ResCreated {
				t.Fatalf("first %s: %s", got, why)
			}
			suffix := ""
			if have.differs {
				suffix = note
			}
			same := indexer("copy", "Site (Prowlarr)", "http://other.example/api", goal)
			for _, c := range []struct {
				it   Item
				want string
			}{
				{indexer("site", "Site", "https://site.example/api", goal), "imported before"},
				{indexer("a", "site", "https://else.example/api", goal), "a Source with this name is here"},
				{indexer("b", "Tracker", "https://site.example/api/", goal), "a Source at this address is already there, kept"},
				{same, "the same as Site, a Source that is here"},
			} {
				for _, dry := range []bool{true, false} {
					r := alreadyRun(t, l)
					r.dry = dry
					if got, why := r.one(GroupSources, c.it); got != ResAlready || why != c.want+suffix {
						t.Errorf("dry %v: %s: %q, want %q", dry, got, why, c.want+suffix)
					}
				}
			}
			// An old app without a goal has nothing to lose.
			none := indexer("b", "Tracker", "https://site.example/api", nil)
			if _, why := alreadyRun(t, l).one(GroupSources, none); why != "a Source at this address is already there, kept" {
				t.Errorf("no goal in the old app: %q", why)
			}
			want := 0
			if have.goal != nil {
				want = 1
			}
			if n := l.count(t, "SELECT count(*) FROM sources"); n != 1 {
				t.Fatalf("Sources: %d, want 1", n)
			}
			if n := l.count(t, "SELECT count(*) FROM sources WHERE json_extract(limits, '$.seed_goal') IS NOT NULL"); n != want {
				t.Fatal("the kept Source's goal was changed")
			}
			if have.goal != nil && have.goal.Ratio != nil {
				if n := l.count(t, "SELECT count(*) FROM sources WHERE json_extract(limits, '$.seed_goal.ratio') = ?", *have.goal.Ratio); n != 1 {
					t.Fatal("the kept Source's ratio was changed")
				}
			}
		})
	}
}
