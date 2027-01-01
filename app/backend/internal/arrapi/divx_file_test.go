package arrapi

import "testing"

// A lower-case ".divx" is a file's ending; "DivX" is a release name's codec.
func TestDivxEndingLeftOutOfReleaseTitle(t *testing.T) {
	for name, want := range map[string]string{"Heat.1995.divx": "Heat.1995", "Heat.1995.DVDRip.DivX": "Heat.1995.DVDRip.DivX"} {
		if got := videoExt.ReplaceAllString(name, ""); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
