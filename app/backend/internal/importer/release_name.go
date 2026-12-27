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

// vouched reports a grabbed file that is this movie's although its name does
// not say so: a person chose the release, or the Source's id put it here and
// its name is a local one with the movie's own year ("Dune Deuxieme Partie 2024
// FRENCH"). A name in no other language may be another work ("RiffTrax ...").
// The file must not name another year than the release or another movie of the
// library, and on the id alone it must be named like the release, or be a
// single word that names nothing.
func (t Target) vouched(c Candidate, p releasename.Result, names []string) bool {
	if !t.byHand && !t.byID {
		return false
	}
	rp := releasename.Parse(t.ReleaseName, releasename.Hints{})
	own, rel := releasename.CleanName(p.Title.Value), releasename.CleanName(rp.Title.Value)
	if rel == "" || p.Year.Value != 0 && p.Year.Value != rp.Year.Value {
		return false
	}
	if !t.byHand {
		local := t.Year != 0 && rp.Year.Value == t.Year && !longerName(rp.Title.Value, names) &&
			(rp.MoreAudio() || slices.ContainsFunc(rp.Languages, func(l string) bool { return l != "en" }))
		if !local || own != rel && (p.Year.Value != 0 || strings.Contains(own, " ")) {
			return false
		}
	}
	return !namesOther(c.Path, p, t.Others) && (own == rel || mediafiles.MatchTitle(rp, t.Others).Title == nil)
}

// readGrab fills in the grabbed release: its name, whether the Source's id
// matched it, and whether a person chose it.
func (t *Target) readGrab(ctx context.Context, s *database.Store, id *int64) {
	if id == nil {
		return
	}
	var rel domain.Release
	if database.Get(ctx, s.Read(), "releases", *id, &rel) != nil {
		return
	}
	t.ReleaseName, t.byID = rel.Name, mediafiles.MatchedByID(rel)
	t.byHand, _ = s.HasEventFor(ctx, "release_chosen_by_hand", *id)
}

// OtherMovies are the library's movies besides id, as the import reads them.
func OtherMovies(ctx context.Context, db *sql.DB, id int64) ([]mediafiles.TitleRef, error) {
	return otherTitles(ctx, db, "movie", id)
}
