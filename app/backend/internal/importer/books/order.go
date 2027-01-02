package books

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// discTrack is a name that starts with both numbers: 1-05.
var discTrack = regexp.MustCompile(`^(\d{1,2})[-.](\d{2,3})\b`)

// found is one book file of the folder.
type found struct {
	File
	dir  string // the folder it is in
	stem string // its name without the extension
	at   Place  // what the folders say
}

func byPlace(a, b Place) int {
	if a.Part != b.Part {
		return a.Part - b.Part
	}
	if a.Disc != b.Disc {
		return a.Disc - b.Disc
	}
	return a.Track - b.Track
}

// distinct says no two files have the same place.
func distinct(at []Place) bool {
	seen := map[Place]bool{}
	for _, p := range at {
		if seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

// placesByName reads part, disc and track from folder and file names. The
// track is the first number after what all names start with, so the number in
// a title such as "Catch 22" does not count. ok is false when the names do
// not number every file.
func placesByName(files []*found) (at []Place, ok bool) {
	at = make([]Place, len(files))
	stems := make([]string, len(files))
	for i, f := range files {
		at[i], stems[i] = f.at, spaced(f.stem)
	}
	all := func(has func(i int) bool) bool {
		for i := range files {
			if !has(i) {
				return false
			}
		}
		return true
	}
	if all(func(i int) bool { n, _ := mark(discMark, stems[i]); return n > 0 }) {
		for i, s := range stems {
			n, pos := mark(discMark, s)
			at[i].Disc, stems[i] = n, s[:pos[0]]+s[pos[1]:]
		}
	} else if all(func(i int) bool { return at[i].Disc == 0 && discTrack.MatchString(stems[i]) }) {
		for i, s := range stems {
			m := discTrack.FindStringSubmatch(s)
			at[i].Disc, _ = strconv.Atoi(m[1])
			at[i].Track, _ = strconv.Atoi(m[2])
		}
		return at, distinct(at)
	}
	// A part number after another number is a piece of a chapter: 03 Part 2.
	if all(func(i int) bool {
		n, pos := mark(partMark, stems[i])
		return n > 0 && at[i].Part == 0 && !digits.MatchString(stems[i][:pos[0]])
	}) {
		for i, s := range stems {
			n, pos := mark(partMark, s)
			at[i].Part, stems[i] = n, s[:pos[0]]+s[pos[1]:]
		}
	}
	start := commonStart(stems)
	numbered := all(func(i int) bool { return digits.MatchString(stems[i][start:]) })
	for i, s := range stems {
		if numbered {
			at[i].Track, _ = strconv.Atoi(digits.FindString(s[start:]))
		}
	}
	// Counting from 0 is a number too, so a place of zeros is none only when no
	// track was found.
	return at, distinct(at) && (numbered || !slices.Contains(at, Place{}))
}

// commonStart is how many bytes all names start with, not cutting a number.
func commonStart(names []string) int {
	if len(names) < 2 {
		return 0
	}
	n := len(names[0])
	for _, s := range names[1:] {
		i := 0
		for i < n && i < len(s) && s[i] == names[0][i] {
			i++
		}
		n = i
	}
	for n > 0 && isDigit(names[0][n-1]) {
		n--
	}
	return n
}

// placesByTag reads disc and track from the tags, keeping folder part/disc
// first and falling back to filename part/disc only when tags alone collide.
func placesByTag(files []*found, names []Place) (at []Place, ok bool) {
	at = make([]Place, len(files))
	for i, f := range files {
		if f.Track == 0 {
			return nil, false
		}
		at[i] = Place{Part: f.at.Part, Disc: f.Disc, Track: f.Track}
		if f.Disc == 0 {
			at[i].Disc = f.at.Disc
		}
	}
	if distinct(at) {
		return at, true
	}
	for i, f := range files {
		at[i] = Place{Part: names[i].Part, Disc: f.Disc, Track: f.Track}
		if f.Disc == 0 {
			at[i].Disc = names[i].Disc
		}
	}
	return at, distinct(at)
}

// inOrder sorts the parts of one recording: by part, disc and track from the
// names, else from the tags, then by name with numbers by value.
func inOrder(files []*found) ([]Part, []Doubt) {
	slices.SortFunc(files, func(a, b *found) int { return NaturalOrder(a.Path, b.Path) })
	names, byName := placesByName(files)
	tagged, byTag := placesByTag(files, names)
	sorted := func(at []Place) []int {
		out := make([]int, len(files))
		for i := range out {
			out[i] = i
		}
		slices.SortStableFunc(out, func(a, b int) int { return byPlace(at[a], at[b]) })
		return out
	}
	at := names
	var doubts []Doubt
	switch {
	case len(files) == 1:
	case byName:
		if !byTag {
			break
		}
		a, b := sorted(names), sorted(tagged)
		for i := range a {
			if a[i] != b[i] {
				doubts = append(doubts, Doubt{OrderDiffers, fmt.Sprintf("part %d is %q by name and %q by tag", i+1, files[a[i]].Path, files[b[i]].Path)})
				break
			}
		}
	case byTag:
		at = tagged
	default:
		for i := range at { // half a numbering would sort worse than none
			at[i].Track = 0
		}
		doubts = append(doubts, Doubt{OrderUnsure, "neither the names nor the tags number every part"})
	}
	if len(files) > 1 && (byName || byTag) {
		if gap := gaps(at); gap != "" {
			doubts = append(doubts, Doubt{PartMissing, gap})
		}
	}
	parts := make([]Part, 0, len(files))
	for _, i := range sorted(at) {
		parts = append(parts, Part{File: files[i].File, Place: at[i]})
	}
	return parts, doubts
}

// gaps names the numbers that are left out, "" when there are none. Numbers
// too far apart to be a count are not judged.
func gaps(at []Place) string {
	missing := func(what string, have []int, fromOne bool) string {
		slices.Sort(have)
		have = slices.Compact(have)
		first, last := have[0], have[len(have)-1]
		if first == 0 && len(have) == 1 || first > 1 && last > 2*len(have)+1 && len(have) < 20 || last-first > 3*len(have) {
			return ""
		}
		if fromOne {
			first = min(first, 1)
		}
		var out []string
		for n := first; n < last && len(out) < 10; n++ {
			if n > 0 && !slices.Contains(have, n) {
				out = append(out, strconv.Itoa(n))
			}
		}
		if out == nil {
			return ""
		}
		return what + " " + strings.Join(out, ", ") + " is not there"
	}
	discs, tracks := map[int][]int{}, map[Place][]int{}
	var parts, order []Place
	for _, p := range at {
		d := Place{Part: p.Part, Disc: p.Disc}
		if tracks[d] == nil {
			order = append(order, d)
		}
		if discs[p.Part] == nil {
			parts = append(parts, Place{Part: p.Part})
		}
		discs[p.Part] = append(discs[p.Part], p.Disc)
		tracks[d] = append(tracks[d], p.Track)
	}
	var numbers []int
	for _, p := range parts {
		numbers = append(numbers, p.Part)
	}
	if len(numbers) > 1 { // one part number for all is in the book's title
		if s := missing("part", numbers, true); s != "" {
			return s
		}
	}
	for _, p := range parts {
		if s := missing("disc", discs[p.Part], len(parts) == 1); s != "" {
			return s
		}
	}
	for _, d := range order {
		what := "track"
		if d.Disc > 0 {
			what = fmt.Sprintf("disc %d, track", d.Disc)
		}
		if s := missing(what, tracks[d], len(order) == 1); s != "" {
			return s
		}
	}
	return ""
}
