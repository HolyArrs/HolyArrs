package importer

import (
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NameImports reports whether the import would take a movie file carrying the
// release's own name as this movie's. A search asks it before it trusts a
// Source's id for a name that matches no title: a release the import would
// refuse for its name is not fetched on its own (#2843). A show's import
// already takes a file named like the grabbed release.
func NameImports(release string, ti mediafiles.Title, size int64) bool {
	year := 0
	if ti.Year != nil {
		year = *ti.Year
	}
	names := OtherNames(ti)
	ref := mediafiles.TitleRef{ID: ti.ID, Name: ti.Name, Aliases: names, Year: year}
	lib := []mediafiles.TitleRef{ref}
	h := releasename.Hints{Size: size}
	p := releasename.Parse(release, h)
	m := mediafiles.MatchTitle(p, lib)
	if m.Title == nil {
		if gp, gm, ok := withoutLeadGroup(release, h, lib); ok {
			p, m = gp, gm
		}
	}
	// A "Local / Original" name is not a path.
	c := Candidate{Path: strings.ReplaceAll(release, "/", " "), Size: size}
	m = grabbedMovie(c, p, m, Target{TitleName: ti.Name, Aliases: names, Year: year, ReleaseName: release}, ref, 1)
	return m.Title != nil && confidence(m.Conf) >= MinConfidence
}
