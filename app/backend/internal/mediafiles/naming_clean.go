package mediafiles

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// keyOldWords in a word's values keeps the title words as they were before
// they followed the old apps' rules for Clean names and years.
const keyOldWords = "\x00oldwords"

var (
	reEndYear   = regexp.MustCompile(` *\(\d{4}\)$`)
	reCleanMark = regexp.MustCompile("['’‘`:?,]((?:s|m|t|ve|ll|d|re)? |$)")
	reCleanLone = regexp.MustCompile(` [-–—,!~=@](?: [-–—,!~=@])* `)
	cleanSigns  = strings.NewReplacer("&", "and", "/", " ", "(", "", ")", "", "[", "", "]", "", "{", "", "}", "",
		`"`, "", "*", "", "<", "", ">", "", "|", "", "İ", "I")
)

// cleanName writes a movie, show or episode name as the old apps' Clean words
// do, so files that came from them keep their names: "Law & Order" gives "Law
// and Order", "The Office (US)" gives "The Office US".
func cleanName(v string) string {
	parts := strings.Split(cleanSigns.Replace(v), "ς") // no accent, but FoldAccents changes it
	for i := range parts {
		parts[i] = releasename.FoldAccents(parts[i])
	}
	v = strings.Join(strings.Fields(strings.Join(parts, "ς")), " ")
	v = reCleanMark.ReplaceAllStringFunc(v, func(m string) string {
		_, n := utf8.DecodeRuneInString(m)
		return m[n:]
	})
	return strings.Join(strings.Fields(reCleanLone.ReplaceAllString(v, " ")), " ")
}

// cleanWord is v, the value of t, as t's Clean word writes it.
func cleanWord(t tok, v string, vals map[string]string) string {
	if vals[keyOldWords] != "" || (t.word != "title" && t.word != "title_year" && t.word != "episode_title") {
		return cleanTitle(v)
	}
	if t.word == "title_year" && reEndYear.MatchString(vals["title"]) {
		v = vals["title"] // it has its year already
	}
	return cleanName(v)
}

// articles are the leading words a sort title moves to the end, by the
// language the title is in. A translated name skips its own language's
// articles and The (many keep an English name), never A or An, so "A bout
// de souffle" stays under A. A language not listed skips only The.
var articles = map[string][]string{
	"":   {"The ", "A ", "An "},
	"en": {"The ", "A ", "An "},
	"fr": {"The ", "Les ", "Le ", "La ", "L'", "L’"},
	"de": {"The ", "Der ", "Die ", "Das "},
	"es": {"The ", "Los ", "Las ", "El ", "La "},
	"it": {"The ", "Gli ", "Il ", "Lo ", "La ", "Le ", "L'", "L’"},
	"pt": {"The ", "Os ", "As ", "O ", "A "},
	"nl": {"The ", "De ", "Het "},
	"hu": {"The ", "Az ", "A "},
	"ca": {"The ", "Els ", "Les ", "El ", "La ", "L'", "L’"},
}

func sortTitle(t string) string { return sortTitleIn(t, "") }

// sortTitleIn moves a leading article of lang to the end: "L'Homme" in
// French becomes "Homme, L'".
func sortTitleIn(t, lang string) string {
	base, _, _ := strings.Cut(lang, "-") // pt-br reads as pt
	list, ok := articles[base]
	if !ok {
		list = []string{"The "}
	}
	for _, a := range list {
		if rest, ok := strings.CutPrefix(t, a); ok && strings.TrimSpace(rest) != "" {
			return rest + ", " + strings.TrimSpace(a)
		}
	}
	return t
}

// titleFirst is the first letter of the sort title with accents dropped, so
// "Élite" files under E next to other E titles.
func titleFirst(t string) string { return titleFirstIn(t, "") }

// titleFirstIn is titleFirst for a title in lang (see sortTitleIn).
func titleFirstIn(t, lang string) string { return letterOf(sortTitleIn(strings.TrimSpace(t), lang)) }

// letterOf is the first letter of t as written: without accents, 0-9 for
// a digit, # for anything else, "" when t is empty.
func letterOf(t string) string {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(t))
	switch {
	case r == utf8.RuneError:
		return ""
	case unicode.IsDigit(r):
		return "0-9"
	case !unicode.IsLetter(r):
		return "#"
	}
	base, _ := utf8.DecodeRuneInString(norm.NFD.String(string(r)))
	return string(unicode.ToUpper(base))
}
