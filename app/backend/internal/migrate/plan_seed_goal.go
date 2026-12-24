package migrate

import (
	"math"
	"strconv"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// noSeedLimit stands for a time the old app leaves without a limit: the
// longest a Source takes, a year. An unset pack time would mean the normal
// time here, and a goal with no part at all the Downloader's.
const noSeedLimit = 525600

// seedGoalOf reads an old app's seeding goal for an indexer, never one that
// ends sooner than there. Meeting either the ratio or the time ends the
// seeding, so a missing part is no limit. done are the settings, in lower
// case, that need no line under Not imported: those carried as they are and
// those the old app leaves unused.
func seedGoalOf(kind Kind, settings map[string]any) (g *domain.SourceSeedGoal, done map[string]bool) {
	done = map[string]bool{}
	number := func(key string, most float64) *float64 {
		f, ok := seedNumber(anyKey(settings, key))
		if !ok || f > most && most != noSeedLimit {
			return nil
		}
		f = min(f, most)
		done[strings.ToLower(key)] = true
		if f <= 0 {
			return nil
		}
		return &f
	}
	minutes := func(key string) *int {
		f := number(key, noSeedLimit)
		if f == nil {
			return nil
		}
		n := max(int(*f), 1)
		return &n
	}
	if kind == Prowlarr {
		g := domain.SourceSeedGoal{Ratio: number("torrentBaseSettings.seedRatio", 1000),
			Minutes: minutes("torrentBaseSettings.seedTime"), PackMinutes: minutes("torrentBaseSettings.packSeedTime")}
		if g.PackMinutes != nil {
			return noSooner(g), done // a goal for packs alone must not cut single episodes short
		}
		return cleanSeedGoal(g), done
	}
	one := domain.SourceSeedGoal{Ratio: number("seedCriteria.seedRatio", 1000), Minutes: minutes("seedCriteria.seedTime")}
	pack := domain.SourceSeedGoal{Ratio: one.Ratio}
	switch kind {
	case Lidarr:
		pack.Minutes = minutes("seedCriteria.discographySeedTime")
	case Sonarr:
		pack.Minutes = minutes("seedCriteria.seasonPackSeedTime")
		packRatio := number("seedCriteria.seasonPackSeedRatio", 1000)
		// Newer Sonarr has a switch for its own season pack goal; with it
		// off the pack settings do nothing there.
		if on := anyKey(settings, "seedCriteria.seasonPackSeedGoal"); on != nil {
			done["seedcriteria.seasonpackseedgoal"] = true
			if f, ok := seedNumber(on); ok && f == 0 {
				done["seedcriteria.seasonpackseedratio"], done["seedcriteria.seasonpackseedtime"] = true, true
				return cleanSeedGoal(one), done
			}
			pack.Ratio = packRatio
		}
	default:
		return cleanSeedGoal(one), done
	}
	if pack.Ratio == nil && pack.Minutes == nil {
		// No goal of their own: packs get the normal one.
		return cleanSeedGoal(one), done
	}
	out := domain.SourceSeedGoal{Ratio: larger(one.Ratio, pack.Ratio), Minutes: one.Minutes, PackMinutes: pack.Minutes}
	for key, r := range map[string]*float64{"seedcriteria.seedratio": one.Ratio, "seedcriteria.seasonpackseedratio": pack.Ratio} {
		if r != nil && (out.Ratio == nil || *r != *out.Ratio) {
			delete(done, key)
		}
	}
	return noSooner(out), done
}

// noSooner fills the times that would otherwise end the seeding sooner.
func noSooner(g domain.SourceSeedGoal) *domain.SourceSeedGoal {
	year := noSeedLimit
	if g.Ratio == nil && g.Minutes == nil {
		g.Minutes = &year
	}
	if g.PackMinutes == nil && g.Minutes != nil {
		g.PackMinutes = &year
	}
	if g.PackMinutes != nil && g.Minutes != nil && *g.PackMinutes == *g.Minutes {
		g.PackMinutes = nil
	}
	return &g
}

func cleanSeedGoal(g domain.SourceSeedGoal) *domain.SourceSeedGoal {
	if g.Ratio == nil && g.Minutes == nil && g.PackMinutes == nil {
		return nil
	}
	return &g
}

// seedNumber reads a number or its text; an empty or missing value is 0.
func seedNumber(v any) (float64, bool) {
	s := strings.TrimSpace(str(v))
	if n, ok := v.(int); ok {
		s = strconv.Itoa(n)
	}
	if s == "" {
		return 0, true
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil && !math.IsNaN(f)
}

// longerSeedGoal is the goal for one site two apps have: it ends no sooner
// than either. An app with no goal leaves the other's, as the goal is the
// site's own rule.
func longerSeedGoal(a, b *domain.SourceSeedGoal) *domain.SourceSeedGoal {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return noSooner(domain.SourceSeedGoal{Ratio: larger(a.Ratio, b.Ratio), Minutes: larger(a.Minutes, b.Minutes), PackMinutes: larger(packMinutes(a), packMinutes(b))})
}

// ratioLeft lists an app's seed ratio that the goal of the merged Source
// could not keep, as the other app's goal has none.
func (b *builder) ratioLeft(merged *domain.SourceSeedGoal, from, name string, was *domain.SourceSeedGoal) {
	if was == nil || was.Ratio == nil || merged != nil && merged.Ratio != nil {
		return
	}
	key := "seedCriteria.seedRatio"
	if appOf(from) == string(Prowlarr) {
		key = "torrentBaseSettings.seedRatio"
	}
	b.not(GroupSources, from+"."+key, name+": "+key, "no Source setting matches it")
}

func packMinutes(g *domain.SourceSeedGoal) *int {
	if g.PackMinutes != nil {
		return g.PackMinutes
	}
	return g.Minutes
}

// larger is the larger of two limits; a missing one is no limit.
func larger[N int | float64](a, b *N) *N {
	if a == nil || b == nil {
		return nil
	}
	v := max(*a, *b)
	return &v
}

// flatSeedSettings copies the seeding goal a backup keeps in a nested object
// to the dotted names the API gives it ("seedCriteria.seedRatio").
func flatSeedSettings(set map[string]any) {
	for _, group := range []string{"seedCriteria", "torrentBaseSettings"} {
		m, _ := anyKey(set, group).(map[string]any)
		for k, v := range m {
			set[group+"."+k] = v
		}
	}
}
