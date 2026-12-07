package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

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

// A Release with no language word on a Cantonese title ("cn") counts as Chinese,
// so rules that want Chinese take it, and it is not held as original-language only.
func TestBareNameOnCantoneseTitleIsChinese(t *testing.T) {
	cn := &TitleRef{OriginalLanguage: "cn"}
	bare := releasename.Parse("Some.Movie.2004.1080p.BluRay.x264-GRP", releasename.Hints{})

	b := GoodEveryday()
	b.Language = LanguageRule{Wanted: []string{"zh"}}
	var v Verdict
	v.language(bare, b, cn)
	if v.failed() {
		t.Fatalf("bare name on a Cantonese title refused by rules wanting Chinese: %+v", v.Reasons)
	}

	b.Language = LanguageRule{Wanted: []string{"zh"}, OriginalOK: true}
	v = Verdict{}
	v.language(bare, b, cn)
	if v.failed() || v.originalOnly {
		t.Fatalf("bare name on a Cantonese title marked original-only though Chinese is wanted: %+v", v.Reasons)
	}

	// Still refused when the wanted language is another one.
	b.Language = LanguageRule{Wanted: []string{"en"}}
	v = Verdict{}
	v.language(bare, b, cn)
	if !v.failed() {
		t.Fatal("bare name on a Cantonese title passed rules wanting English only")
	}
}
