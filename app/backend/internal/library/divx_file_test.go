package library

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A folder whose only video ends in .divx is found by the Library scan.
func TestPlanAdoptDivxFile(t *testing.T) {
	s := open(t)
	lf := addFolder(t, s)
	md := &metadata.Static{Movies: []metadata.Movie{tagMovie("949", "Heat", 1995, "tt0113277"), tagMovie("348", "Alien", 1979, "")}}
	writeFile(t, filepath.Join(lf.Path, "Heat (1995)", "Heat (1995).divx"), "h")
	writeFile(t, filepath.Join(lf.Path, "Alien (1979)", "ALIEN.DIVX"), "a")
	p, err := PlanAdopt(context.Background(), s.Read(), md, lf.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := byFolder(p)
	for folder, want := range map[string]string{"Heat (1995)": "Heat (1995).divx", "Alien (1979)": "ALIEN.DIVX"} {
		if c := got[folder]; c.Status != "matched" || c.Main != folder+"/"+want {
			t.Errorf("%s: %+v", folder, c)
		}
	}
}
