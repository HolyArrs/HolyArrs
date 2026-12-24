package library

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// TestConvertFormat: language, release type, edition and year tests are
// taken by meaning; a kind that cannot be taken skips the whole format.
func TestConvertFormat(t *testing.T) {
	cases := []struct {
		app   string
		in    FormatSpec
		kind  string
		value string
		skip  string
	}{
		{"sonarr", FormatSpec{Implementation: "LanguageSpecification", Language: "de"}, "language", "de", ""},
		{"sonarr", FormatSpec{Implementation: "LanguageSpecification", Language: "en", Except: true}, "language", "!en", ""},
		{"radarr", FormatSpec{Implementation: "LanguageSpecification", Language: "any", Except: true}, "", "", "language"},
		{"sonarr", FormatSpec{Implementation: "LanguageSpecification", Language: ""}, "", "", "language"},
		{"sonarr", FormatSpec{Implementation: "ReleaseTypeSpecification", Value: "3"}, "release_type", "season_pack", ""},
		{"radarr", FormatSpec{Implementation: "ReleaseTypeSpecification", Value: "3"}, "", "", "release type"},
		{"radarr", FormatSpec{Implementation: "EditionSpecification", Value: `\bIMAX\b`}, "edition", `\bIMAX\b`, ""},
		{"radarr", FormatSpec{Implementation: "YearSpecification", Min: 1990, Max: 1999}, "year", "1990-1999", ""},
		{"radarr", FormatSpec{Implementation: "YearSpecification", Min: 2000, Max: 1999}, "", "", "year"},
		{"radarr", FormatSpec{Implementation: "QualityModifierSpecification", Value: "5"}, "modifier", "remux", ""},
		{"radarr", FormatSpec{Implementation: "QualityModifierSpecification", Value: "3"}, "", "", "quality modifier"},
		{"sonarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "1"}, "indexer_flag", "freeleech", ""},
		{"sonarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "8"}, "indexer_flag", "internal", ""},
		{"radarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "8"}, "indexer_flag", "golden", ""},
		{"radarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "32"}, "indexer_flag", "internal", ""},
		{"sonarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "16"}, "indexer_flag", "scene", ""},
		{"radarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "128"}, "indexer_flag", "scene", ""},
		{"radarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "64"}, "", "", "indexer flag"},
		{"sonarr", FormatSpec{Implementation: "IndexerFlagSpecification", Value: "512"}, "", "", "indexer flag"},
		{"sonarr", FormatSpec{Implementation: "IndexerFlagSpecification"}, "", "", "indexer flag"},
		{"sonarr", FormatSpec{Implementation: "ReleaseTitleSpecification", Value: strings.Repeat("a", 1001)}, "", "", "unreadable pattern"},
	}
	for _, c := range cases {
		specs, skipped := ConvertFormat(c.app, []FormatSpec{c.in})
		if c.skip != "" {
			if len(skipped) != 1 || skipped[0] != c.skip || len(specs) != 0 {
				t.Errorf("%s %+v: specs %+v skipped %v, want skipped %s", c.app, c.in, specs, skipped, c.skip)
			}
			continue
		}
		if len(skipped) != 0 || len(specs) != 1 || specs[0].Kind != c.kind || specs[0].Value != c.value {
			t.Errorf("%s %+v: specs %+v skipped %v, want %s=%s", c.app, c.in, specs, skipped, c.kind, c.value)
		}
	}
	// Every flag either app is read as must be one the judge can test.
	for app, flags := range map[string]map[int]string{"sonarr": sonarrFlags, "radarr": radarrFlags} {
		for n, f := range flags {
			if !slices.Contains(mediafiles.IndexerFlags, f) {
				t.Errorf("%s flag %d is %q, which no test takes", app, n, f)
			}
		}
	}
	over := mediafiles.SpecMaxTests + 1
	want := "more than " + strconv.Itoa(mediafiles.SpecMaxTests) + " tests"
	if _, skipped := ConvertFormat("sonarr", make([]FormatSpec, over)); len(skipped) != 1 || skipped[0] != want {
		t.Errorf("%d tests: skipped %v, want [%s]", over, skipped, want)
	}
}

// TestConvertBigGroupList: TRaSH's largest formats, Anime LQ Groups (137
// group tests) and Radarr's LQ (101), are taken whole.
func TestConvertBigGroupList(t *testing.T) {
	for _, n := range []int{101, 137} {
		in := make([]FormatSpec, n)
		for i := range in {
			in[i] = FormatSpec{Name: "Group " + strconv.Itoa(i), Implementation: "ReleaseGroupSpecification", Value: "^(LQGRP" + strconv.Itoa(i) + ")$"}
		}
		specs, skipped := ConvertFormat("radarr", in)
		if len(skipped) != 0 || len(specs) != n {
			t.Errorf("%d group tests: %d specs, skipped %v", n, len(specs), skipped)
		}
	}
}
