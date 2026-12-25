package migrate

import (
	"encoding/json"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func seedIndexer(name, base string, set map[string]any) Provider {
	all := map[string]any{"baseUrl": base}
	for k, v := range set {
		all[k] = v
	}
	return Provider{Name: name, Kind: "Torznab", Enabled: true, Priority: 25, Protocol: "torrent", Settings: all}
}

func goalText(g *domain.SourceSeedGoal) string {
	b, _ := json.Marshal(g)
	return string(b)
}

func TestSeedGoalComesOver(t *testing.T) {
	for _, c := range []struct {
		name string
		kind Kind
		set  map[string]any
		want string
		left string // settings listed as not moved
	}{
		{"radarr", Radarr, map[string]any{"seedCriteria.seedRatio": 1.5, "seedCriteria.seedTime": int64(4320)}, `{"ratio":1.5,"minutes":4320}`, ""},
		{"text numbers", Radarr, map[string]any{"seedCriteria.seedRatio": "2", "seedCriteria.seedTime": "60"}, `{"ratio":2,"minutes":60}`, ""},
		{"whole ratio", Radarr, map[string]any{"seedCriteria.seedRatio": int64(2)}, `{"ratio":2}`, ""},
		{"unset", Radarr, map[string]any{"seedCriteria.seedRatio": "", "seedCriteria.seedTime": int64(0)}, `null`, ""},
		{"out of range", Radarr, map[string]any{"seedCriteria.seedRatio": 5000.0, "seedCriteria.seedTime": int64(60)}, `{"minutes":60}`, "seedCriteria.seedRatio"},
		{"sonarr without the pack choice", Sonarr, map[string]any{"seedCriteria.seedTime": int64(60), "seedCriteria.seasonPackSeedTime": int64(120)}, `{"minutes":60,"pack_minutes":120}`, ""},
		{"sonarr packs on", Sonarr, map[string]any{"seedCriteria.seedRatio": 1.0, "seedCriteria.seasonPackSeedGoal": int64(1), "seedCriteria.seasonPackSeedTime": int64(10080), "seedCriteria.seasonPackSeedRatio": 3.0}, `{"ratio":3,"pack_minutes":10080}`, "seedCriteria.seedRatio"},
		{"sonarr pack ratio lower", Sonarr, map[string]any{"seedCriteria.seedRatio": 3.0, "seedCriteria.seasonPackSeedGoal": int64(1), "seedCriteria.seasonPackSeedRatio": 1.0}, `{"ratio":3}`, "seedCriteria.seasonPackSeedRatio"},
		{"sonarr pack with only a ratio", Sonarr, map[string]any{"seedCriteria.seedTime": int64(60), "seedCriteria.seasonPackSeedGoal": int64(1), "seedCriteria.seasonPackSeedRatio": 3.0}, `{"minutes":60,"pack_minutes":525600}`, "seedCriteria.seasonPackSeedRatio"},
		{"sonarr pack with only a time", Sonarr, map[string]any{"seedCriteria.seedRatio": 1.0, "seedCriteria.seasonPackSeedGoal": int64(1), "seedCriteria.seasonPackSeedTime": int64(120)}, `{"minutes":525600,"pack_minutes":120}`, "seedCriteria.seedRatio"},
		{"sonarr packs on and empty", Sonarr, map[string]any{"seedCriteria.seedTime": int64(60), "seedCriteria.seasonPackSeedGoal": int64(1)}, `{"minutes":60}`, ""},
		{"sonarr with only a pack goal", Sonarr, map[string]any{"seedCriteria.seasonPackSeedGoal": int64(1), "seedCriteria.seasonPackSeedRatio": 1.0, "seedCriteria.seasonPackSeedTime": int64(120)}, `{"minutes":525600,"pack_minutes":120}`, "seedCriteria.seasonPackSeedRatio"},
		{"a time over a year", Radarr, map[string]any{"seedCriteria.seedTime": int64(1000000)}, `{"minutes":525600}`, ""},
		{"older sonarr, no pack time", Sonarr, map[string]any{"seedCriteria.seedRatio": 1.0, "seedCriteria.seedTime": int64(60)}, `{"ratio":1,"minutes":60,"pack_minutes":525600}`, ""},
		{"lidarr, no discography time", Lidarr, map[string]any{"seedCriteria.seedRatio": 1.0, "seedCriteria.seedTime": int64(60)}, `{"ratio":1,"minutes":60,"pack_minutes":525600}`, ""},
		{"sonarr packs off", Sonarr, map[string]any{"seedCriteria.seedTime": int64(60), "seedCriteria.seasonPackSeedGoal": int64(0), "seedCriteria.seasonPackSeedTime": int64(120), "seedCriteria.seasonPackSeedRatio": 3.0}, `{"minutes":60}`, ""},
		{"lidarr", Lidarr, map[string]any{"seedCriteria.seedTime": int64(60), "seedCriteria.discographySeedTime": int64(240)}, `{"minutes":60,"pack_minutes":240}`, ""},
		{"prowlarr with only a pack time", Prowlarr, map[string]any{"torrentBaseSettings.packSeedTime": int64(90)}, `{"minutes":525600,"pack_minutes":90}`, ""},
		{"prowlarr", Prowlarr, map[string]any{"torrentBaseSettings.seedRatio": 1.0, "torrentBaseSettings.seedTime": int64(90), "torrentBaseSettings.packSeedTime": int64(180)}, `{"ratio":1,"minutes":90,"pack_minutes":180}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := BuildPlan([]Input{{1, &Snapshot{Kind: c.kind, Indexers: []Provider{seedIndexer("Site", "http://site.example/api", c.set)}}}}, Choices{})
			if got := goalText(item(t, p, GroupSources, "source:site").Source.SeedGoal); got != c.want {
				t.Errorf("goal %s, want %s", got, c.want)
			}
			var left []string
			for _, n := range p.NotMoved {
				if i := strings.LastIndex(n.What, ": "); i >= 0 && strings.Contains(strings.ToLower(n.What), "seed") {
					left = append(left, n.What[i+2:])
				}
			}
			if got := strings.Join(left, ","); got != c.left {
				t.Errorf("left behind %q, want %q", got, c.left)
			}
		})
	}
}

// A usenet indexer has no seeding goal.
func TestSeedGoalOnlyForTorrents(t *testing.T) {
	ix := seedIndexer("Site", "http://site.example/api", map[string]any{"seedCriteria.seedRatio": 1.5})
	ix.Kind, ix.Protocol = "Newznab", "usenet"
	p := BuildPlan([]Input{{1, &Snapshot{Kind: Radarr, Indexers: []Provider{ix}}}}, Choices{})
	if g := item(t, p, GroupSources, "source:site").Source.SeedGoal; g != nil {
		t.Fatalf("goal %s", goalText(g))
	}
}

// One site in two apps keeps the goal that seeds longer. Meeting either part
// ends the seeding, so a part one app leaves unset is not taken from the other.
func TestSeedGoalOfOneSiteInTwoApps(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b map[string]any
		want string
	}{
		{"the larger", map[string]any{"seedCriteria.seedRatio": 1.0, "seedCriteria.seedTime": int64(600)}, map[string]any{"seedCriteria.seedRatio": 2.0, "seedCriteria.seedTime": int64(60)}, `{"ratio":2,"minutes":600,"pack_minutes":525600}`},
		{"only one has a goal", map[string]any{}, map[string]any{"seedCriteria.seedRatio": 2.0}, `{"ratio":2}`},
		{"a shared part", map[string]any{"seedCriteria.seedRatio": 2.0}, map[string]any{"seedCriteria.seedRatio": 1.0, "seedCriteria.seedTime": int64(60)}, `{"ratio":2}`},
		{"nothing shared", map[string]any{"seedCriteria.seedRatio": 1.0}, map[string]any{"seedCriteria.seedTime": int64(60)}, `{"minutes":525600}`},
	} {
		so := &Snapshot{Kind: Sonarr, Indexers: []Provider{seedIndexer("Site", "http://site.example/api", c.a)}}
		ra := &Snapshot{Kind: Radarr, Indexers: []Provider{seedIndexer("Site", "http://site.example/api", c.b)}}
		for _, in := range [][]Input{{{1, so}, {2, ra}}, {{2, ra}, {1, so}}} {
			p := BuildPlan(in, Choices{})
			if got := goalText(item(t, p, GroupSources, "source:site").Source.SeedGoal); got != c.want {
				t.Errorf("%s: %s, want %s", c.name, got, c.want)
			}
			listed := 0
			for _, n := range p.NotMoved {
				if n.What == "Site: seedCriteria.seedRatio" {
					listed++
				}
			}
			if want := strings.Count(c.name, "nothing shared"); listed != want {
				t.Errorf("%s: the ratio is listed %d times, want %d", c.name, listed, want)
			}
		}
	}
}

// A backup keeps the goal in a nested object, the API in dotted names.
func TestSeedGoalFromABackupRow(t *testing.T) {
	for _, c := range []struct{ kind, set, want string }{
		{"radarr", `{"baseUrl":"http://site.example/api","seedCriteria":{"seedRatio":1.5,"seedTime":60}}`, `{"ratio":1.5,"minutes":60}`},
		{"prowlarr", `{"baseUrl":"http://site.example/api","torrentBaseSettings":{"seedRatio":1.5,"packSeedTime":90}}`, `{"ratio":1.5,"pack_minutes":90}`},
	} {
		ix := provider(map[string]any{"id": int64(1), "name": "Site", "implementation": "Torznab", "protocol": int64(2), "settings": c.set}, func(any) []string { return nil })
		p := BuildPlan([]Input{{1, &Snapshot{Kind: Kind(c.kind), Indexers: []Provider{ix}}}}, Choices{})
		if got := goalText(item(t, p, GroupSources, "source:site").Source.SeedGoal); got != c.want {
			t.Errorf("%s: %s, want %s", c.kind, got, c.want)
		}
	}
}

// The goal is stored on the Source the import makes.
func TestSeedGoalIsStored(t *testing.T) {
	l := newMoveLabWith(t, func(radarr, _, _ *Snapshot) {
		radarr.Indexers[0].Settings["seedCriteria.seedRatio"] = 1.5
		radarr.Indexers[0].Settings["seedCriteria.seedTime"] = int64(60)
	})
	if mv := l.move(t, Choices{}); mv.State != "done" {
		t.Fatalf("move %+v", mv)
	}
	if n := l.count(t, "SELECT count(*) FROM sources WHERE name = 'Nyaa' AND json_extract(limits, '$.seed_goal.ratio') = 1.5 AND json_extract(limits, '$.seed_goal.minutes') = 60"); n != 1 {
		t.Fatal("the seeding goal was not stored")
	}
}

// Every goal ends no sooner than each app's own, in any order of the apps.
func TestLongerSeedGoalAnyOrder(t *testing.T) {
	r := func(f float64) *float64 { return &f }
	m := func(n int) *int { return &n }
	all := []*domain.SourceSeedGoal{{Ratio: r(2), Minutes: m(10)}, {Ratio: r(1)}, {Minutes: m(100)}, {Ratio: r(3), PackMinutes: m(50)}, {Minutes: m(20), PackMinutes: m(500)}}
	for _, a := range all {
		for _, b := range all {
			for _, c := range all {
				got := goalText(longerSeedGoal(longerSeedGoal(a, b), c))
				for _, other := range []*domain.SourceSeedGoal{longerSeedGoal(longerSeedGoal(c, b), a), longerSeedGoal(longerSeedGoal(a, c), b)} {
					if goalText(other) != got {
						t.Fatalf("%s %s %s: %s or %s", goalText(a), goalText(b), goalText(c), got, goalText(other))
					}
				}
				out := longerSeedGoal(longerSeedGoal(a, b), c)
				for _, g := range []*domain.SourceSeedGoal{a, b, c} {
					if out.Ratio != nil && (g.Ratio == nil || *out.Ratio < *g.Ratio) || out.Minutes != nil && *out.Minutes != noSeedLimit && (g.Minutes == nil || *out.Minutes < *g.Minutes) {
						t.Fatalf("%s ends sooner than %s", goalText(out), goalText(g))
					}
				}
			}
		}
	}
}
