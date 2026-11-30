package mediafiles

import "testing"

// Every language the reader names can be wanted, so a Romanian or Romansh
// Pick rule saves (#760), and "any language" fits the limit.
func TestPickRulesWantAnyReadLanguage760(t *testing.T) {
	for _, l := range []string{"ro", "bg", "fa", "ta", "id", "rm", "mn", "ka", "en"} {
		if !pickLangs[l] {
			t.Errorf("%s cannot be wanted", l)
		}
	}
	if pickLangs["xx"] {
		t.Error("xx can be wanted")
	}
	if len(PickLanguages()) != len(langNames) {
		t.Errorf("PickLanguages %d, names %d", len(PickLanguages()), len(langNames))
	}
}
