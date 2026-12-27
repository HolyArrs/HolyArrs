package library

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// movieByTag is the movie an id tag (as reTMDBTag reads it) names;
// metadata.ErrNotFound when nobody knows the id.
func movieByTag(ctx context.Context, md metadata.Provider, tag []string) (AdoptMatch, []string, error) {
	id := TagID(tag)
	if id == "" {
		return AdoptMatch{}, nil, metadata.ErrNotFound
	}
	m, err := md.Movie(ctx, id)
	if err == nil && m.IDs["tmdb"] == "" {
		err = metadata.ErrNotFound
	}
	return AdoptMatch{TMDB: m.IDs["tmdb"], Name: m.Name, Year: m.Year, Score: 1, Poster: m.Poster}, m.OtherNames, err
}

// fileTag is the id tag in brackets on file, the video that becomes the File
// of the movie folder rel: "8½ (1963)/8½ (1963) {tmdb-422}.mkv". It is nil
// when the folder's own name has a tag, which comes first, and for a loose
// video, which is looked up by its own name.
func fileTag(rel, file string) []string {
	if file == "" || file == rel || reTMDBTag.MatchString(path.Base(rel)) {
		return nil
	}
	tags := reIDTagParts.FindAllString(path.Base(file), -1)
	for _, source := range []string{"tmdb", "imdb"} {
		for _, t := range tags {
			if m := reTMDBTag.FindStringSubmatch(t); m != nil && strings.EqualFold(m[1], source) && TagID(m) != "" {
				return m
			}
		}
	}
	return nil
}

// matchMovieFolder matches the movie folder rel by the id tag on its File,
// else by its name. A file whose movie has neither the folder's year nor its
// name may be in the wrong folder: its movie is offered first, to be checked.
func matchMovieFolder(ctx context.Context, md metadata.Provider, rel, file string, budget *int) (string, int, []AdoptMatch, error) {
	tag := fileTag(rel, file)
	if tag == nil {
		return matchCandidateWithBudget(ctx, md, rel, budget)
	}
	m, others, err := movieByTag(ctx, md, tag)
	if errors.Is(err, metadata.ErrNotFound) {
		return matchCandidateWithBudget(ctx, md, rel, budget)
	}
	name, year := FolderName(matchingLookup(rel))
	if err != nil {
		return name, year, nil, err
	}
	fits := year == 0 || m.Year == 0 || max(year-m.Year, m.Year-year) <= 1 ||
		slices.ContainsFunc(append(others, m.Name), func(n string) bool { return NameScore(name, 0, n, 0) >= MatchUnsure })
	if fits {
		return name, year, []AdoptMatch{m}, nil
	}
	m.Score = MatchSure - 0.01
	_, _, ms, err := matchCandidateWithBudget(ctx, md, rel, budget)
	if ctx.Err() != nil {
		return name, year, nil, err
	}
	ms = slices.DeleteFunc(ms, func(o AdoptMatch) bool { return o.TMDB == m.TMDB })
	return name, year, append([]AdoptMatch{m}, ms...), nil
}

// LibraryFirst moves the one title already in the Library to the front of
// the matches that fit a folder equally well: another folder of it is a
// likelier find than another title of the same name. owner gives a match's
// Library title, 0 for none.
func LibraryFirst(ms []AdoptMatch, owner func(AdoptMatch) (int64, error)) {
	at := -1
	for i := 0; i < len(ms) && ms[i].Score == ms[0].Score && ms[i].Score >= MatchSure; i++ {
		id, err := owner(ms[i])
		if err != nil || id != 0 && at >= 0 {
			return
		}
		if id != 0 {
			at = i
		}
	}
	if at > 0 {
		m := ms[at]
		copy(ms[1:at+1], ms[:at])
		ms[0] = m
	}
}

// matchDoubt says why the match of c must be checked by a person before the
// folder counts as one more copy of that title; "" when it is sure.
func matchDoubt(c *AdoptCandidate) string {
	label := func(m AdoptMatch) string {
		if m.Year == 0 {
			return m.Name
		}
		return fmt.Sprintf("%s (%d)", m.Name, m.Year)
	}
	switch {
	case c.Match == nil:
		return ""
	case c.Match.Score < MatchSure:
		return fmt.Sprintf("best match %s at %.0f%%; check it", label(*c.Match), c.Match.Score*100)
	case len(c.Others) > 0 && c.Others[0].Score >= c.Match.Score:
		return fmt.Sprintf("%s and %s both fit this folder name; check which one it is", label(*c.Match), label(c.Others[0]))
	}
	return ""
}

// copyRecorded says the main video of c is on record as a file of the
// Version, so a person already said the folder is a copy of that title.
func copyRecorded(ctx context.Context, db Reader, c *AdoptCandidate, versionID int64) bool {
	files, err := database.Select[mediafiles.File](ctx, db, "files", "version_id = ? AND relative_path = ? LIMIT 1", versionID, c.Main)
	return err == nil && len(files) > 0
}
