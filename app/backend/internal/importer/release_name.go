package importer

import (
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NameImports reports whether the import would take a file carrying the
// release's own name as this movie's or show's. A search asks it before it
// trusts a Source's id for a name that matches no title: a release the import
// would refuse for its name is not fetched on its own (#2843).
func NameImports(release string, ti mediafiles.Title, size int64) bool {
	show := ti.Kind == "show"
	year := 0
	if ti.Year != nil {
		year = *ti.Year
	}
	names := OtherNames(ti)
	ref := mediafiles.TitleRef{ID: ti.ID, Name: ti.Name, Aliases: names, Year: year, Kind: ti.Kind}
	h := releasename.Hints{Size: size, Show: show}
	p := releasename.Parse(release, h)
	lib := []mediafiles.TitleRef{ref}
	m := mediafiles.MatchTitle(p, lib)
	if m.Title == nil {
		if gp, gm, ok := withoutLeadGroup(release, h, lib); ok {
			p, m = gp, gm
		}
	}
	// A "Local / Original" name is not a path.
	path := strings.ReplaceAll(release, "/", " ")
	if show {
		all := append([]string{ti.Name}, names...)
		return m.Title != nil || grabShortName(p.Title.Value, release, releasename.Hints{Show: true}, all) || bracketedName(path, p.Title.Value, all)
	}
	m = grabbedMovie(Candidate{Path: path, Size: size}, p, m, Target{TitleName: ti.Name, Aliases: names, Year: year, ReleaseName: release}, ref, 1)
	return m.Title != nil && confidence(m.Conf) >= MinConfidence
}
