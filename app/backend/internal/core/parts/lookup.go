package parts

import (
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
)

// All lists the parts in the order screens show them. Books is included only
// while its held-back switch is on.
func All() []Part {
	all := startup.Parts()
	if !startup.FeatureOn(startup.Books) {
		return all
	}
	out := make([]Part, 0, len(all)+1)
	inserted := false
	for _, p := range all {
		out = append(out, p)
		if p == Music {
			out = append(out, Books)
			inserted = true
		}
	}
	if !inserted {
		out = append(out, Books)
	}
	return out
}

// Routes, Screens, Loops and JobKinds are copies of the registry's owners.
func Routes() map[string]Owner   { return startup.OwnersOf(startup.RouteOwners) }
func Screens() map[string]Owner  { return startup.OwnersOf(startup.ScreenOwners) }
func Loops() map[string]Owner    { return startup.OwnersOf(startup.LoopOwners) }
func JobKinds() map[string]Owner { return startup.OwnersOf(startup.JobOwners) }

// RouteOwner is the owner of one route pattern; ok is false when no part
// names it.
func RouteOwner(pattern string) (Owner, bool) { return startup.OwnerOf(startup.RouteOwners, pattern) }

// LoopOwner is the owner of one loop, "" when no part names it.
func LoopOwner(name string) Owner { o, _ := startup.OwnerOf(startup.LoopOwners, name); return o }

// JobOwner is the owner of one Job kind, "" when no part names it.
func JobOwner(kind string) Owner { o, _ := startup.OwnerOf(startup.JobOwners, kind); return o }

// Valid reports whether p is a registered part (or Books while its switch is on).
func Valid(p Part) bool {
	if p == Books {
		return startup.FeatureOn(startup.Books)
	}
	return startup.PartKnown(p)
}

// PartLabel is the part's display name on screen.
func PartLabel(p Part) string {
	if p == Books {
		return "Books"
	}
	return p.Label()
}

// Of is the Owner for one part.
func Of(p Part) Owner { return Owner(p) }

// Books is on while its held-back switch is on and not switched off in Parts.
const Books Part = "books"

// HeldBack says o is behind a held-back switch that is off: nothing of it is
// shown anywhere, not even as a part that is off.
func HeldBack(o Owner) bool { return o == Of(Books) && !startup.FeatureOn(startup.Books) }

// ForTitleKind maps a title kind (movie, show, artist, book) or a Library
// folder kind (music, book) to its part.
func ForTitleKind(kind string) (Part, bool) {
	switch kind {
	case "movie":
		return Movies, true
	case "show", "episode", "season":
		return Shows, true
	case "artist", "music", "album", "track":
		return Music, true
	case "book":
		return Books, true
	}
	return "", false
}
