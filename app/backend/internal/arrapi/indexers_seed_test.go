package arrapi

import (
	"slices"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func seedBody(fields map[string]any) map[string]any {
	var l []any
	for k, v := range fields {
		l = append(l, map[string]any{"name": k, "value": v})
	}
	return map[string]any{"fields": l}
}

func TestSeedGoalOfProwlarrFields(t *testing.T) {
	cases := []struct {
		name, side string
		fields     map[string]any
		ratio      float64 // 0 unset
		min, pack  int     // 0 unset
	}{
		{"sonarr all", "sonarr", map[string]any{"seedCriteria.seedRatio": 1.5, "seedCriteria.seedTime": 4320.0, "seedCriteria.seasonPackSeedTime": 10080.0}, 1.5, 4320, 10080},
		{"lidarr discography", "lidarr", map[string]any{"seedCriteria.seedTime": 60.0, "seedCriteria.discographySeedTime": 120.0, "seedCriteria.seasonPackSeedTime": 999.0}, 0, 60, 120},
		{"text numbers", "radarr", map[string]any{"seedCriteria.seedRatio": "2", "seedCriteria.seedTime": "30"}, 2, 30, 0},
		{"nulls are unset", "sonarr", map[string]any{"seedCriteria.seedRatio": nil, "seedCriteria.seedTime": nil}, 0, 0, 0},
		{"odd values are dropped, not refused", "sonarr", map[string]any{"seedCriteria.seedRatio": -1.0, "seedCriteria.seedTime": 1.5, "seedCriteria.seasonPackSeedTime": "soon"}, 0, 0, 0},
		{"too big is dropped", "sonarr", map[string]any{"seedCriteria.seedRatio": 5000.0, "seedCriteria.seedTime": 9e9}, 0, 0, 0},
	}
	for _, c := range cases {
		g := (&handler{side: c.side}).seedGoalOf(seedBody(c.fields))
		var ratio float64
		var min, pack int
		if g != nil {
			if g.Ratio != nil {
				ratio = *g.Ratio
			}
			if g.Minutes != nil {
				min = *g.Minutes
			}
			if g.PackMinutes != nil {
				pack = *g.PackMinutes
			}
		}
		if ratio != c.ratio || min != c.min || pack != c.pack {
			t.Errorf("%s: got %v %v %v", c.name, ratio, min, pack)
		}
		if c.ratio == 0 && c.min == 0 && c.pack == 0 && g != nil {
			t.Errorf("%s: want nil goal, got %+v", c.name, g)
		}
	}
}

func TestSeedFieldsReadBack(t *testing.T) {
	r, m := 1.5, 60
	g := &domain.SourceSeedGoal{Ratio: &r, Minutes: &m}
	if seedFieldOf(g, "seedcriteria.seedratio") != 1.5 || seedFieldOf(g, "seedcriteria.seedtime") != 60 || seedFieldOf(g, "seedcriteria.seasonpackseedtime") != nil {
		t.Fatal("read back differs")
	}
	if !sameSeedGoal(nil, nil) || sameSeedGoal(g, nil) || !sameSeedGoal(g, &domain.SourceSeedGoal{Ratio: &r, Minutes: &m}) {
		t.Fatal("sameSeedGoal")
	}
}

// Prowlarr's push carries its own categories and seed goal; the categories a
// person added to the Source stay.
func TestPushKeepsMoreCategories(t *testing.T) {
	more := &domain.SourceMoreCategories{Movie: []int{5070}}
	src := domain.Source{Format: "torznab", Categories: map[string][]int{"movie": {2000}}, Limits: domain.SourceLimits{MoreCategories: more}}
	in := (&handler{side: "radarr"}).shared(src, push{format: "torznab", protocol: "torrent", url: "http://prowlarr:9696/1/api", cats: []int{2000, 2040}}, "Lab")
	if in.Limits == nil || in.Limits.MoreCategories != more {
		t.Fatalf("limits %+v", in.Limits)
	}
	if !slices.Equal(in.Categories["movie"], []int{2000, 2040}) {
		t.Fatalf("categories %v", in.Categories)
	}

	// Only Sonarr sends this site: Movies stays as long as it is ticked and has
	// numbers of its own.
	p := push{format: "torznab", protocol: "torrent", url: "http://prowlarr:9696/1/api", cats: []int{5000}}
	for _, c := range []struct {
		kinds []string
		more  *domain.SourceMoreCategories
		want  []string
	}{
		{[]string{"tv", "movie"}, more, []string{"movie", "tv"}},
		{[]string{"tv"}, more, []string{"tv"}},
		{[]string{"tv", "movie"}, nil, []string{"tv"}},
	} {
		src := domain.Source{Format: "torznab", Kinds: c.kinds, Limits: domain.SourceLimits{MoreCategories: c.more}}
		if in := (&handler{side: "sonarr"}).shared(src, p, "Lab"); !slices.Equal(in.Kinds, c.want) {
			t.Errorf("%v with %+v: kinds %v, want %v", c.kinds, c.more, in.Kinds, c.want)
		}
	}
}
