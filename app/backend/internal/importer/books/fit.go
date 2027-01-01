package books

import (
	"slices"
	"strings"
)

// Fit says how well a name fits the title of a book.
type Fit int

const (
	NoFit Fit = iota
	// PieceFits: the title is one piece of the name, or the other way round,
	// and nobody knows what the rest is. It can be another book of a series.
	PieceFits
	// Fits: the same title, or all that comes with it is known.
	Fits
)

// FitTitle compares what a file or folder is called with a book's title. people
// and others are the names that may come with the title and say nothing against
// it: authors and narrators, the series and the subtitle.
func FitTitle(name, title string, people, others []string) Fit {
	n, t := titleOf(name), titleOf(title)
	switch {
	case n.whole == "" || t.whole == "":
		return NoFit
	case n.whole == t.whole:
		return Fits
	}
	is := map[string]bool{}
	for _, k := range people {
		is[person(k)] = true
		for _, w := range strings.Fields(key(k)) { // "Ellwood, Mara" is two pieces
			is[w] = true
		}
	}
	for _, k := range others {
		is[plainKey(k)] = true
		for _, p := range titleOf(k).pieces {
			is[p] = true
		}
	}
	delete(is, "")
	explained := func(p string) bool {
		bare := stemKey(volumeMark.ReplaceAllString(p, " "))
		return is[p] || is[person(p)] || bare == "" || is[bare] || onlySubtitle.MatchString(p)
	}
	for _, x := range [][2][]string{{n.all(), t.all()}, {t.all(), n.all()}} {
		long, short := x[0], x[1]
		for i := 0; i+len(short) <= len(long); i++ {
			if !slices.Equal(long[i:i+len(short)], short) {
				continue
			}
			if rest := slices.Concat(long[:i], long[i+len(short):]); !slices.ContainsFunc(rest, func(p string) bool { return !explained(p) }) {
				return Fits
			}
			return PieceFits
		}
	}
	return NoFit
}

// SamePerson says two names can be one person's: the same words in any order,
// or the same last name with first names that only differ in being cut short.
func SamePerson(a, b string) bool {
	if x := person(a); x == "" || x == person(b) {
		return x != ""
	}
	x, y := inOrderOfUse(a), inOrderOfUse(b)
	if len(x) < 2 || len(y) < 2 || x[len(x)-1] != y[len(y)-1] {
		return false
	}
	short := false
	for i := 0; i < min(len(x), len(y))-1; i++ {
		switch {
		case x[i] == y[i]:
		case len([]rune(x[i])) == 1 && strings.HasPrefix(y[i], x[i]), len([]rune(y[i])) == 1 && strings.HasPrefix(x[i], y[i]):
			short = true
		default:
			return false
		}
	}
	return short || x[0] == y[0]
}

// inOrderOfUse are the words of a name, first names first.
func inOrderOfUse(name string) []string {
	if last, first, ok := strings.Cut(name, ","); ok && !strings.Contains(first, ",") {
		name = first + " " + last
	}
	return strings.Fields(key(name))
}

// ShortTitle is a title as it is best searched for: without its subtitle, what
// is in brackets, and what it says about the copy.
func ShortTitle(name string) string {
	name = inBrackets.ReplaceAllString(spaced(name), "")
	if head, _, ok := strings.Cut(name, ":"); ok && len(strings.TrimSpace(head)) > 2 {
		name = head
	}
	name = noise.ReplaceAllString(name, " ")
	return strings.Trim(strings.Join(strings.Fields(name), " "), " -,")
}

// NameParts are the pieces of a file or folder name that a dash parts, such as
// author and title in "Mara Ellwood - The Salt Lantern", with a number before
// one taken off.
func NameParts(name string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(strings.NewReplacer(" - ", "\x00", " – ", "\x00").Replace(spaced(name)), func(r rune) bool { return r == 0 }) {
		if p = strings.TrimSpace(leadNumber.ReplaceAllString(p, "")); p != "" && strings.Trim(p, "0123456789. ") != "" {
			out = append(out, p)
		}
	}
	return out
}

// LeadPlace is the number a folder in a series starts with, such as 2 in
// "2 - The Drowned Observatory" and "Book 2 - The Drowned Observatory"; empty
// when there is none.
func LeadPlace(name string) string {
	name = spaced(name)
	if m := leadNumber.FindString(name); m != "" {
		return strings.TrimLeft(strings.Trim(m, " -._)"), "0")
	}
	if m := volumeMark.FindStringSubmatchIndex(name); m != nil && m[0] == 0 {
		_, place := volumeIn(name)
		return place
	}
	return ""
}

// SameName says two names are the same but for small words and signs.
func SameName(a, b string) bool { return plainKey(a) != "" && plainKey(a) == plainKey(b) }
