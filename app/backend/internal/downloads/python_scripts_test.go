package downloads

import (
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestPythonScriptsFailTheDownload(t *testing.T) {
	for name, files := range map[string]map[string][]byte{
		"loose":              {packedRel + "/run.py": []byte("x")},
		"in a subfolder":     {packedRel + "/app/lib/run.py": []byte("x"), packedRel + "/readme.txt": []byte("x")},
		"in a zip":           {packedRel + ".zip": zipOf(t, map[string]int{"run.py": bigEnough})},
		"in a zip subfolder": {packedRel + ".zip": zipOf(t, map[string]int{"app/lib/run.py": bigEnough, "readme.txt": 5})},
	} {
		t.Run(name, func(t *testing.T) {
			w, m := setup(t)
			root := importsFor(t, w, m)
			id := grabbed(t, w, m)
			finishWith(t, w, m, root, files)
			wantFailedPath(t, w, id, "dangerous files: run.py", true)
			nothingUnpackedLeft(t, root)
		})
	}
}

func TestStrayPythonScriptKeepsAMovie(t *testing.T) {
	w, m := setup(t)
	root := importsFor(t, w, m)
	id := grabbed(t, w, m)
	finishWith(t, w, m, root, map[string][]byte{
		packedRel + "/" + packedRel + ".mkv": make([]byte, bigEnough),
		packedRel + "/tools/rename.py":       []byte("x"),
	})
	if d := w.download(t, id); d.State != "finished" {
		t.Fatalf("download %s %v", d.State, d.StateReason)
	}
	if sl := w.slot(t); sl.State != mediafiles.SlotInLibrary {
		t.Fatalf("slot %s %v, want in_library", sl.State, sl.LastReason)
	}
	if len(w.fake.deleted) != 0 || w.release(t).State == "turned_down" {
		t.Fatalf("deleted %v, release %s", w.fake.deleted, w.release(t).State)
	}
}

func TestReasonNamesPythonScriptsBesidePrograms(t *testing.T) {
	files := []File{{Name: "a/setup.exe"}, {Name: "a/lib/run.py"}}
	if got := dangerous(files); !slices.Equal(got, []string{"setup.exe", "run.py"}) {
		t.Fatalf("dangerous %v", got)
	}
}
