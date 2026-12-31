package books

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// severalHours is the length from which each file of a set is as likely a
// book as a part of one, whatever they are called.
const severalHours = 8 * 60 * 60 * 1000

var (
	// volumeMark is how a title counts whole books. A part can be either.
	volumeMark = regexp.MustCompile(`(?i)(?:\b(?:book|vol\.?|volume) ?[-#.]? ?|#)(\d{1,3}(?:\.\d{1,2})?|` + numberWord + `)\b`)
	// onlySubtitle is what follows a title and never is one; it is matched with a key.
	onlySubtitle = regexp.MustCompile(`(?:^| )(?:novel|novella)$|^novel of |^memoir$`)
)

// inSeries is a book's place in each series, by the key of the series. The key
// is "" for a place whose series is not named.
type inSeries map[string]string

// inSeries reads the places from the tags and then, for a series without one
// there, from the names given.
func (f *found) inSeries(names ...string) inSeries {
	out := inSeries{}
	for _, s := range f.Hints.Series {
		if _, err := strconv.ParseFloat(s.Place, 64); err != nil {
			continue
		}
		k := plainKey(s.Value)
		if had, ok := out[k]; ok && had != s.Place {
			out[k] = "" // two places are none
			continue
		}
		out[k] = s.Place
	}
	maps.DeleteFunc(out, func(_, place string) bool { return place == "" })
	for _, name := range names {
		if k, place := volumeIn(name); place != "" && out[k] == "" {
			out[k] = place
		}
	}
	return out
}

// allNames are the names a file can tell its place by.
func (f *found) allNames() []string { return []string{f.tag(false), f.stem, f.tag(true)} }

// volumeIn reads the series and place from a name: "Night Ferry (The Lamps,
// Book 2)" is 2 of the Lamps.
func volumeIn(name string) (series, place string) {
	name = spaced(name)
	m := volumeMark.FindStringSubmatchIndex(name)
	if m == nil || manyBooks.MatchString(name) {
		return "", ""
	}
	for _, p := range titleOf(name[:m[0]]).all() {
		series = p
	}
	place = name[m[2]:m[3]]
	if n, err := strconv.ParseFloat(place, 64); err == nil {
		return series, strconv.FormatFloat(n, 'f', -1, 64)
	}
	return series, strconv.Itoa(markNumber(place))
}

// Volumes are the places in a series the names of one book's files give, each
// with the key of its series, "" when the name has none. A number before the
// title counts a series the name leaves out, and names that count up to more
// than one place count parts, so neither says anything of the book.
func Volumes(names []string) []SeriesHint {
	var out []SeriesHint
	for _, name := range names {
		series, place := volumeIn(name)
		if place == "" {
			continue
		}
		if after := volumeMark.FindStringIndex(spaced(name))[1]; series == "" && stemKey(spaced(name)[after:]) != "" {
			continue
		}
		at := slices.IndexFunc(out, func(h SeriesHint) bool { return h.Value == series })
		if at < 0 {
			out = append(out, SeriesHint{Hint: Hint{Value: series}, Place: place})
		} else if out[at].Place != place {
			out[at].Place = ""
		}
	}
	return slices.DeleteFunc(out, func(h SeriesHint) bool { return h.Place == "" })
}

// seriesOf are the places all the files share.
func seriesOf(files []*found) inSeries {
	out := files[0].inSeries(files[0].allNames()...)
	delete(out, "")
	for _, f := range files[1:] {
		other := f.inSeries(f.allNames()...)
		maps.DeleteFunc(out, func(k, place string) bool { return other[k] != place })
	}
	return out
}

// apartFrom says the two have different places in one series, so they are two
// books whatever their titles are.
func (s inSeries) apartFrom(other inSeries) bool {
	for k, place := range s {
		if had, ok := other[k]; ok && had != place {
			return true
		}
	}
	return false
}

func (s inSeries) shares(other inSeries) bool {
	for k, place := range s {
		if other[k] == place {
			return true
		}
	}
	return false
}

// splitVolumes splits files that say they are different books of a series: by
// their tags, or long files by their names. Each book must have the length of
// one, since chapters are numbered like that too. nil when they do not say so.
func splitVolumes(files []*found) [][]*found {
	long := averageLength(files) >= wholeBook
	for _, byName := range []bool{false, true} {
		if byName && !long {
			break
		}
		at := map[*found]inSeries{}
		for _, f := range files {
			if byName {
				at[f] = f.inSeries(f.allNames()...)
			} else {
				at[f] = f.inSeries()
			}
		}
		for _, k := range slices.Sorted(maps.Keys(at[files[0]])) {
			groups := by(files, func(f *found) string { return at[f][k] })
			if k != "" && len(groups) > 1 && !slices.ContainsFunc(groups, func(g []*found) bool {
				return at[g[0]][k] == "" || averageLength(g) < wholeBook/len(g)
			}) {
				return groups
			}
		}
	}
	return nil
}

// severalVolumes gives the reason why the files of one recording may be whole
// books, "" when there is none.
func severalVolumes(files []*found) string {
	long, books := averageLength(files) >= wholeBook, 0
	at, ids := inSeries{}, []string{}
	for _, f := range files {
		mine := f.inSeries(f.allNames()...)
		if !long {
			delete(mine, "") // the chapters of a book in Book 1 and Book 2
		}
		for _, k := range slices.Sorted(maps.Keys(mine)) {
			if had, ok := at[k]; ok && had != mine[k] {
				return fmt.Sprintf("its files are numbered as book %s and book %s", had, mine[k])
			}
			at[k] = mine[k]
		}
		var own []string
		for _, h := range f.Hints.ASINs {
			own = append(own, h.Value)
		}
		if len(ids) > 0 && len(own) > 0 && !slices.ContainsFunc(own, func(id string) bool { return slices.Contains(ids, id) }) {
			return fmt.Sprintf("its files have the store ids %s and %s", ids[0], own[0])
		}
		if len(ids) == 0 {
			ids = own
		}
		if f.LengthMS >= severalHours {
			books++
		}
	}
	if books > 1 {
		return fmt.Sprintf("%d of its files have the length of a book", books)
	}
	return ""
}

// said is what explains the rest of a title when only a piece of it agrees.
type said struct {
	names  []string
	in     inSeries
	series map[string]bool
	others map[string]bool // people and subtitles
}

func whatIsKnown(names []string, in inSeries, h Hints) said {
	k := said{names, in, map[string]bool{}, map[string]bool{}}
	for s := range in {
		k.series[s] = true
	}
	for _, s := range h.Series {
		k.series[plainKey(s.Value)] = true
	}
	for _, s := range h.Subtitles {
		k.others[plainKey(s.Value)] = true
	}
	for _, p := range slices.Concat(h.Authors, h.Narrators) {
		k.others[person(p.Value)] = true
		for _, w := range strings.Fields(key(p.Value)) { // "Ellwood, Mara" is two pieces
			k.others[w] = true
		}
	}
	return k
}

// person is a name in any order of its words.
func person(s string) string {
	w := strings.Fields(key(s))
	slices.Sort(w)
	return strings.Join(w, " ")
}

// sameBook says that two forms whose titles agree only in a piece are surely
// one book: they have the same place in a series, or the rest of the longer
// title is a series, a person or a subtitle. Without that, "Lamps" can be the
// first book and "Lamps: Night Ferry" the second.
func sameBook(a, b said) bool {
	if a.in.shares(b.in) {
		return true
	}
	for _, x := range a.names {
		for _, y := range b.names {
			if restKnown(x, y, a, b) || restKnown(y, x, a, b) {
				return true
			}
		}
	}
	return false
}

// restKnown says short is a piece of long and the other pieces are explained.
func restKnown(short, long string, a, b said) bool {
	is := titleOf(short).whole
	if is == "" {
		return false
	}
	pieces := titleOf(inBrackets.ReplaceAllString(spaced(long), "")).all()
	at := slices.Index(pieces, is)
	if at < 0 {
		pieces = titleOf(long).pieces
		if at = slices.Index(pieces, is); at < 0 {
			return false
		}
	}
	before, after := pieces[:at], pieces[at+1:]
	after = slices.DeleteFunc(slices.Clone(after), onlySubtitle.MatchString)
	if len(before)+len(after) == 0 {
		return true
	}
	if a.series[is] || b.series[is] {
		return false
	}
	explained := func(p string) bool {
		s := stemKey(p)
		return a.others[p] || b.others[p] || a.others[person(p)] || b.others[person(p)] || a.series[p] || b.series[p] || s != "" && (a.series[s] || b.series[s]) || volumeMark.MatchString(p)
	}
	// "The Lamps 2 - Night Ferry": what comes before with a number is the series.
	numbered := slices.ContainsFunc(before, digits.MatchString)
	return (numbered || !slices.ContainsFunc(before, func(p string) bool { return !explained(p) })) &&
		!slices.ContainsFunc(after, func(p string) bool { return !explained(p) })
}
