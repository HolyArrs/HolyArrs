package books

import "slices"

// maxPieces is how many pieces of a title are looked at. No real one has more.
const maxPieces = 16

// title is a name made ready to compare, so that each name is taken apart once
// however many it is compared with.
type title struct {
	whole  string   // its plainKey
	pieces []string // those of its pieces, as in "The Lamp Cycle 2 - Night Ferry"
}

func titleOf(s string) title {
	t := title{whole: plainKey(s)}
	for _, p := range apart.Split(spaced(s), maxPieces) {
		k := plainKey(leadNumber.ReplaceAllString(p, ""))
		if k != "" && k != t.whole && !slices.Contains(t.pieces, k) {
			t.pieces = append(t.pieces, k)
		}
	}
	return t
}

// all are the pieces, or the whole when the title has only one.
func (t title) all() []string {
	if len(t.pieces) == 0 && t.whole != "" {
		return []string{t.whole}
	}
	return t.pieces
}

// agree says whether two names can be the same title: equal, or one is a whole
// piece of the other. A title that only starts with the other is another book.
func agree(a, b string) bool {
	x := newIndex()
	x.add(0, a)
	return x.find([]string{b}, func(int, bool) bool { return true }) == 0
}

// index finds what goes by a title without comparing it with every other.
type index struct{ whole, piece map[string][]int }

func newIndex() *index { return &index{map[string][]int{}, map[string][]int{}} }

// add gives entry n more names.
func (x *index) add(n int, names ...string) {
	put := func(at map[string][]int, k string) {
		if had := at[k]; len(had) == 0 || had[len(had)-1] != n {
			at[k] = append(had, n)
		}
	}
	for _, s := range names {
		t := titleOf(s)
		if t.whole == "" {
			continue
		}
		put(x.whole, t.whole)
		for _, p := range t.pieces {
			put(x.piece, p)
		}
	}
}

// find gives the first entry that agrees with one of the names and fits, -1
// when there is none. One with the same whole title goes before one that only
// shares a piece.
func (x *index) find(names []string, fits func(n int, whole bool) bool) int {
	titles := make([]title, 0, len(names))
	for _, s := range names {
		if t := titleOf(s); t.whole != "" {
			titles = append(titles, t)
		}
	}
	among := func(list []int, whole bool) int {
		if i := slices.IndexFunc(list, func(n int) bool { return fits(n, whole) }); i >= 0 {
			return list[i]
		}
		return -1
	}
	for _, t := range titles {
		if n := among(x.whole[t.whole], true); n >= 0 {
			return n
		}
	}
	for _, t := range titles {
		if n := among(x.piece[t.whole], false); n >= 0 {
			return n
		}
		for _, p := range t.pieces {
			if n := among(x.whole[p], false); n >= 0 {
				return n
			}
		}
	}
	return -1
}
