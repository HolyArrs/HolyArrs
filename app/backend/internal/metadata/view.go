package metadata

import (
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// View is what one person may see: a Kid's age-rating limit ("" for none)
// and the Library parts (movies, shows, music) hidden from them (#1346).
// The zero View sees everything.
type View struct {
	Max    string
	Hidden []string
}

// Limited says the View holds anything back.
func (v View) Limited() bool { return v.Max != "" || len(v.Hidden) > 0 }

// Hides says the kind (movie, show, artist, album, music...) is in a part
// hidden from the person. Nobody sees a book while the books switch is
// off: not the owner, and not in safe mode.
func (v View) Hides(kind string) bool {
	p, ok := parts.ForTitleKind(kind)
	if ok && parts.HeldBack(parts.Of(p)) {
		return true
	}
	return ok && slices.Contains(v.Hidden, string(p))
}

// Allows says the person may see a title of that kind and rating.
func (v View) Allows(kind, rating string) bool {
	return !v.Hides(kind) && RatingAllows(v.Max, kind, rating)
}

// LibraryParts are the parts a person's Library access can hide.
var LibraryParts = []string{string(parts.Movies), string(parts.Shows), string(parts.Music)}

// ShownLibraryParts are the Library parts that can be hidden right now
// (including books while the books switch is on).
func ShownLibraryParts() []string {
	if startup.FeatureOn(startup.Books) {
		return append(slices.Clone(LibraryParts), string(parts.Books))
	}
	return LibraryParts
}

// CleanHidden keeps the known Library parts of a hidden list, once each,
// in order; unknown values drop.
func CleanHidden(in []string) []string {
	out := []string{}
	for _, p := range ShownLibraryParts() {
		if slices.Contains(in, p) {
			out = append(out, p)
		}
	}
	return out
}

// CleanHiddenPreserving is CleanHidden that also keeps a previously saved
// "books" entry while the books switch is off, so editing a person with the
// switch off does not drop their hidden books setting.
func CleanHiddenPreserving(in, prev []string) []string {
	out := CleanHidden(in)
	if !startup.FeatureOn(startup.Books) && slices.Contains(prev, string(parts.Books)) && !slices.Contains(out, string(parts.Books)) {
		out = append(out, string(parts.Books))
	}
	return out
}

// NoMusic says music stays out for the person: a Kid (music has no
// ratings) or Music hidden from them.
func (v View) NoMusic() bool { return v.Max != "" || v.Hides("artist") }

// NoBooks says books stay out for the person (switch off or Books hidden).
func (v View) NoBooks() bool { return v.Hides("book") }

// HiddenKinds are the title kinds (movie, show, artist, book) of the hidden
// parts.
func (v View) HiddenKinds() []any {
	var out []any
	for _, k := range []string{"movie", "show", "artist", "book"} {
		if v.Hides(k) {
			out = append(out, k)
		}
	}
	return out
}
