package migrate

import "testing"

// A Sonarr season folder that starts with {Series TitleTheYear} comes over.
func TestTranslatePatternTitleTheYear(t *testing.T) {
	got, why, ok := translatePattern("{Series TitleTheYear} - Season {season:0}", ourWords)
	if want := "{sort_title_year} - Season {season}"; !ok || got != want {
		t.Fatalf("got %q ok=%v (%s), want %q", got, ok, why, want)
	}
}
