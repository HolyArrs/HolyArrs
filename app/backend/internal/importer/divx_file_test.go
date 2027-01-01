package importer

import (
	"path/filepath"
	"testing"
)

// A download whose video ends in .divx is imported; the ending is written in lower case.
func TestPlanDivxFile(t *testing.T) {
	for _, ext := range []string{".divx", ".DIVX"} {
		dl, lib := t.TempDir(), t.TempDir()
		write(t, filepath.Join(dl, relName+ext), 1000)
		cands, err := Scan(dl)
		if err != nil {
			t.Fatal(err)
		}
		steps := Plan(cands, target(lib))
		if len(steps) != 1 || steps[0].Method != "hardlink" || filepath.Ext(steps[0].TargetPath) != ".divx" {
			t.Fatalf("%s: %+v", ext, steps)
		}
	}
	if !IsVideo(".divx") || !IsMedia(".divx") {
		t.Fatal(".divx is not a video")
	}
}
