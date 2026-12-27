package importer

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NameImports reports whether the import would take a movie file named like
// release, which a Source's id put on ti. A search asks it before it fetches
// such a release on its own (#2843). It asks Plan itself, so the search and the
// import can not disagree. others gives the library's other movies.
func NameImports(release string, size int64, ti mediafiles.Title, others []mediafiles.TitleRef) bool {
	t := Target{TitleID: ti.ID, TitleName: ti.Name, Aliases: OtherNames(ti), ReleaseName: release, byID: true, Others: others, Naming: &mediafiles.NamingSettings{}}
	if ti.Year != nil {
		t.Year = *ti.Year
	}
	// A "Local / Original" name is not a path.
	return Plan([]Candidate{{Path: strings.ReplaceAll(release, "/", " ") + ".mkv", Size: size}}, t)[0].Method == "hardlink"
}

// withIDName gives the movie's other names, with the grabbed release's name
// added when the Source's id vouches for it: a person chose the release, or it
// is a local name with the movie's own year ("Dune Deuxieme Partie 2024 FRENCH").
// A name in no other language may be another work ("RiffTrax ..."), and one that
// another movie in the library goes by is never added.
func withIDName(t Target) []string {
	if !t.byID || t.ReleaseName == "" {
		return t.Aliases
	}
	p := releasename.Parse(t.ReleaseName, releasename.Hints{})
	local := t.Year != 0 && p.Year.Value == t.Year && !longerName(p.Title.Value, append([]string{t.TitleName}, t.Aliases...)) &&
		(p.MoreAudio() || slices.ContainsFunc(p.Languages, func(l string) bool { return l != "en" }))
	if p.Title.Value == "" || !local && !t.byHand || mediafiles.MatchTitle(p, t.Others).Title != nil {
		return t.Aliases
	}
	return append(slices.Clone(t.Aliases), p.Title.Value)
}

// readGrab fills in what the grabbed release says: its name, whether the
// Source's id matched it, and whether a person chose it.
func (t *Target) readGrab(ctx context.Context, s *database.Store, id *int64) {
	if id == nil {
		return
	}
	var rel domain.Release
	if database.Get(ctx, s.Read(), "releases", *id, &rel) != nil {
		return
	}
	t.ReleaseName, t.byID = rel.Name, mediafiles.MatchedByID(rel)
	if t.byID {
		t.byHand, _ = s.HasEventFor(ctx, "release_chosen_by_hand", *id)
	}
}

// OtherMovies are the library's movies besides id, as the import reads them.
func OtherMovies(ctx context.Context, db *sql.DB, id int64) ([]mediafiles.TitleRef, error) {
	return otherTitles(ctx, db, "movie", id)
}
