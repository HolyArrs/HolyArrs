package releasename

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// reAfterTitle is the word a release name writes right after its title.
var reAfterTitle = regexp.MustCompile(`^(?:19|20)\d\d$|^s\d+(?:e\d+)*$`)

// SampleWord says a name holds one of titles that has the word "sample" in
// it ("Free Sample"), and whether the name has the word outside those titles
// too, as a clip of such a title does. A title with no other word counts only at
// the start, before a year or an episode number ("Sample.2019.1080p"): it cannot
// be told from the mark anywhere else.
func SampleWord(name string, titles ...string) (inTitle, outside bool) {
	// Release names leave an apostrophe out: "Grandmas.Sample".
	words := func(s string) []string {
		return strings.Fields(WholeName(strings.NewReplacer("'", "", "’", "").Replace(s)))
	}
	file := words(name)
	if !slices.Contains(file, "sample") {
		return false, false
	}
	var known [][]string
	other := func(s string) bool { return s != "sample" && strings.ContainsFunc(s, unicode.IsLetter) }
	add := func(w []string) {
		if slices.Contains(w, "sample") && slices.ContainsFunc(w, other) {
			known = append(known, w)
		}
	}
	for _, n := range titles {
		w := words(n)
		add(w)
		if len(w) > 1 && isArticle(w[0]) {
			add(w[1:])                             // "Free.Sample" for "The Free Sample"
			add(append(slices.Clone(w[1:]), w[0])) // "Sample, The"
		}
	}
	// The longest first, so "The Free Sample" is not read as "Free Sample".
	slices.SortStableFunc(known, func(a, b []string) int { return len(b) - len(a) })
	for _, w := range known {
		for i := 0; i+len(w) <= len(file); i++ {
			if slices.Equal(file[i:i+len(w)], w) {
				file, inTitle = slices.Replace(file, i, i+len(w), ""), true
				break
			}
		}
	}
	if len(file) > 1 && file[0] == "sample" && reAfterTitle.MatchString(file[1]) &&
		slices.ContainsFunc(titles, func(t string) bool { return slices.Equal(words(t), []string{"sample"}) }) {
		file[0], inTitle = "", true
	}
	return inTitle, slices.Contains(file, "sample")
}
