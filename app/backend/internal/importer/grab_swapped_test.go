package importer

import (
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const swappedRel = "Robby.Muller.Living.The.Light.2018.1080p.WEBRip.x264.AAC5.1-[YTS.MX]"

func swappedTarget(name string) Target {
	return Target{TitleID: 1, TitleName: name, Year: 2018, ReleaseName: swappedRel, SlotIDs: []int64{1}, LibraryPath: "/lib", FolderName: "x"}
}

func planOne(file string, t Target) mediafiles.PlanStep {
	return Plan([]Candidate{{Path: filepath.Join("/dl", file), Size: 1000}}, t)[0]
}

func TestPlanGrabbedMovieNameSwapped(t *testing.T) {
	for _, c := range []struct{ name, file string }{
		{"Living the Light: Robby Müller", swappedRel + ".mp4"},
		{"Living the Light - Robby Müller", swappedRel + ".mp4"},
		{"The Light: Robby Müller", "Robby.Muller.The.Light.2018.1080p.mp4"},
		{"Living the Light: Robby Müller", "Robby.Muller.Living.The.Light.1080p.mp4"}, // no year: the release's
		{"Living the Light: Robby Müller", "1080p.mkv"}, // the file names nothing
	} {
		tg := swappedTarget(c.name)
		if s := planOne(c.file, tg); s.Method != "hardlink" {
			t.Errorf("%q, %q: %s %v", c.name, c.file, s.Method, s.Why)
		}
	}
}

func TestPlanGrabbedMovieNameSwappedRefused(t *testing.T) {
	tg := swappedTarget("Living the Light: Robby Müller")
	other := tg
	other.Others = []mediafiles.TitleRef{{ID: 2, Name: "Robby Müller Living the Light", Year: 2018}}
	byHand := tg
	byHand.ReleaseName = ""
	for _, c := range []struct {
		why, file string
		t         Target
	}{
		{"another year", "Robby.Muller.Living.The.Light.2019.1080p.mp4", tg},
		{"not the grab", swappedRel + ".mp4", byHand},
		{"another movie owns the name", swappedRel + ".mp4", other},
		{"different words", "Robby.Muller.Living.The.Dark.2018.1080p.mp4", tg},
		{"a word missing", "Muller.Living.The.Light.2018.1080p.mp4", tg},
		{"no colon", "Light.The.Living.2018.1080p.mp4", swappedTarget("Living the Light")},
		{"three parts", "C.D.A.B.2018.1080p.mp4", swappedTarget("Aa Bb: Cc Dd: Ee Ff")},
		{"plain hyphen", "Man.Spider.2018.1080p.mp4", swappedTarget("Spider-Man")},
	} {
		if s := planOne(c.file, c.t); s.Method == "hardlink" {
			t.Errorf("%s: %q imported: %v", c.why, c.file, s.Why)
		}
	}
}
