package importer

import "testing"

// #3007: an edition tag's longer wording is the cut a release names.
func TestEditionKeyLongWording(t *testing.T) {
	for long, short := range map[string]string{"Extended Edition": "Extended", "Extended Cut": "Extended", "Criterion Collection": "Criterion"} {
		if EditionKey(long) != EditionKey(short) {
			t.Errorf("%q is not %q", long, short)
		}
	}
	for _, neutral := range []string{"Theatrical Cut", "Remastered Edition", "Criterion Collection"} {
		if CutKey(neutral) != "" {
			t.Errorf("%q names a cut: %q", neutral, CutKey(neutral))
		}
	}
	for _, other := range []string{"Director's Cut", "Final Cut", "Ultimate Extended Edition", "Special Edition"} {
		if EditionKey(other) == "extended" || CutKey(other) == "" {
			t.Errorf("%q folded into %q", other, EditionKey(other))
		}
	}
}
