package mediafiles

import "testing"

// TMDB writes Cantonese as "cn"; release names say Chinese or Cantonese, read as "zh".
func TestSameLanguageChinese(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"zh", "cn", true}, {"zh", "yue", true}, {"cn", "zh", true}, {"ja", "ja", true},
		{"zh", "ja", false}, {"en", "cn", false}, {"ko", "zh", false},
	} {
		if got := sameLanguage(c.a, c.b); got != c.want {
			t.Errorf("sameLanguage(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
