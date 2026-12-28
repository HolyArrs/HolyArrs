package migrate

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

// The Office season 4: TheTVDB lists five double episodes as two each, so
// from its second episode on the two sources give one number to two episodes.
type officeEp struct {
	tmdb, tvdb, tvdbLast int
	day, name            string
}

var officeFour = []officeEp{
	{1, 1, 2, "2007-09-27", "Fun Run"}, {2, 3, 4, "2007-10-04", "Dunder Mifflin Infinity"}, {3, 5, 6, "2007-10-11", "Launch Party"},
	{4, 7, 8, "2007-10-18", "Money"}, {5, 9, 9, "2007-10-25", "Local Ad"}, {6, 10, 10, "2007-11-01", "Branch Wars"},
	{7, 11, 11, "2007-11-08", "Survivor Man"}, {8, 12, 12, "2007-11-15", "The Deposition"}, {9, 13, 13, "2008-04-10", "Dinner Party"},
	{10, 14, 14, "2008-04-17", "Chair Model"}, {11, 15, 15, "2008-04-24", "Night Out"}, {12, 16, 16, "2008-05-01", "Did I Stutter?"},
	{13, 17, 17, "2008-05-08", "Job Fair"}, {14, 18, 19, "2008-05-15", "Goodbye, Toby"},
}

var officeIDs = map[string]string{"tmdb": "211", "tvdb": "414217", "imdb": "tt16867040"}

// officeShow is the season as one source lists it.
func officeShow(source string) metadata.Show {
	sh := cunk(officeIDs)
	sh.Source, sh.Seasons = source, []metadata.Season{{Number: 4}}
	add := func(n int, day, name string) {
		sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 4, Number: n, Name: name, ID: fmt.Sprintf("%s%d", source, n), AirDate: tmDay(day), AirDay: day})
	}
	for _, e := range officeFour {
		switch {
		case source == "tmdb":
			add(e.tmdb, e.day, e.name)
		case e.tvdbLast > e.tvdb:
			add(e.tvdb, e.day, e.name+" (1)")
			add(e.tvdbLast, e.day, e.name+" (2)")
		default:
			add(e.tvdb, e.day, e.name)
		}
	}
	return sh
}

// officeLab is a Sonarr holding the season, and these details sources here.
// files are the TheTVDB numbers that have a file.
func officeLab(t *testing.T, off []sources.EpisodeNumber, from []string, files ...int) *moveLab {
	t.Helper()
	num, seas, offs := cunkNumbering, cunkSeasons, cunkEpisodesOff
	t.Cleanup(func() { cunkNumbering, cunkSeasons, cunkEpisodesOff = num, seas, offs })
	cunkNumbering, cunkSeasons, cunkEpisodesOff = nil, []Season{{Number: 4, Monitored: true}}, off
	var have []TitleFile
	var paths []string
	for _, e := range officeShow("tvdb").Episodes {
		o := OldEpisode{Season: 4, Number: e.Number, AirDate: e.AirDay, Title: e.Name}
		cunkNumbering = append(cunkNumbering, o)
		for _, n := range files {
			if n == e.Number {
				name := fmt.Sprintf("Cunk.on.Earth.S04E%02d.1080p.WEB.mkv", n)
				have, paths = append(have, TitleFile{Name: name, Quality: "WEBDL-1080p", Episodes: []OldEpisode{o}}), append(paths, "Season 04/"+name)
			}
		}
	}
	l, _ := cunkSetupOld(t, cunkSonarr, []metadata.Show{officeShow("tmdb")}, have, paths...)
	src := metadata.ShowSources{}
	for _, s := range from {
		src[s] = &manyShows{list: []metadata.Show{officeShow(s)}}
	}
	l.mv.Library.Shows = src
	return l
}

func (l *moveLab) showID(t *testing.T) (id int64, source string) {
	t.Helper()
	if err := l.st.Read().QueryRow("SELECT id, metadata_source FROM titles WHERE kind = 'show'").Scan(&id, &source); err != nil {
		t.Fatal(err)
	}
	return id, source
}

// landsOn is the episode name a release is taken for.
func (l *moveLab) landsOn(t *testing.T, release string) string {
	t.Helper()
	id, _ := l.showID(t)
	eps, err := mediafiles.TitleEpisodes(context.Background(), l.st.Read(), id)
	if err != nil {
		t.Fatal(err)
	}
	var refs []mediafiles.EpisodeRef
	for _, e := range eps {
		refs = append(refs, mediafiles.RefOf(e))
	}
	found, why := mediafiles.MatchEpisodes(releasename.Parse(release, releasename.Hints{Show: true}), "aired", refs)
	if len(found) != 1 {
		return fmt.Sprintf("%d episodes (%s)", len(found), why)
	}
	return found[0].Name
}

// A show with files, known to Sonarr by its TheTVDB id, comes in on TheTVDB
// as one without files does (importSource).
func TestMoveShowWithFilesComesInOnTheTVDB(t *testing.T) {
	for name, files := range map[string][]int{"no files": nil, "with files": {12, 16}} {
		t.Run(name, func(t *testing.T) {
			l := officeLab(t, nil, []string{"tmdb", "tvdb"}, files...)
			l.move(t, Choices{})
			if _, src := l.showID(t); src != "tvdb" {
				t.Errorf("the show follows %s, want tvdb", src)
			}
			if got := l.landsOn(t, "Cunk.on.Earth.S04E12.1080p.WEB-DL-GRP"); got != "The Deposition" {
				t.Errorf("S04E12 is taken for %q, in Sonarr it is The Deposition", got)
			}
		})
	}
}

// The show is kept on TMDB (TheTVDB not to be had): a release that gives only
// TheTVDB's number still means the episode it means in Sonarr.
func TestMovedShowOnTMDBReadsReleaseNumbersAsSonarr(t *testing.T) {
	l := officeLab(t, nil, []string{"tmdb"}, 12, 16)
	l.move(t, Choices{})
	for release, want := range map[string]string{
		"Cunk.on.Earth.S04E12.1080p.WEB-DL-GRP":                "The Deposition",
		"Cunk.on.Earth.S04E13.1080p.WEB-DL-GRP":                "Dinner Party",
		"Cunk.on.Earth.S04E16.1080p.WEB-DL-GRP":                "Did I Stutter?",
		"Cunk.on.Earth.S04E12.The.Deposition.1080p.WEB-DL-GRP": "The Deposition",
	} {
		if got := l.landsOn(t, release); got != want {
			t.Errorf("%s is taken for %q, want %q", release, got, want)
		}
	}
}

// Episodes switched off in Sonarr are the same episodes here, whatever their
// number: The Deposition (its E12), and both halves of Goodbye, Toby.
func TestMoveSwitchesOffTheSameEpisodes(t *testing.T) {
	off := []sources.EpisodeNumber{{Season: 4, Episode: 12}, {Season: 4, Episode: 18}, {Season: 4, Episode: 19}}
	for from, want := range map[string]string{
		"tmdb": `["The Deposition","Goodbye, Toby"]`,
		"tvdb": `["The Deposition","Goodbye, Toby (1)","Goodbye, Toby (2)"]`,
	} {
		t.Run(from, func(t *testing.T) {
			l := officeLab(t, off, []string{"tmdb", from})
			if from == "tmdb" {
				l = officeLab(t, off, []string{"tmdb"}, 9)
			}
			l.move(t, Choices{})
			if got := l.offNames(t, "i.keep_up_to_date = 0"); got != want {
				t.Errorf("switched off here: %s, want %s", got, want)
			}
		})
	}
}

func (l *moveLab) offNames(t *testing.T, where string) string {
	t.Helper()
	rows, err := l.st.Read().Query(`SELECT i.name FROM items i JOIN slots s ON s.item_id = i.id JOIN versions v ON v.id = s.version_id
		WHERE i.kind = 'episode' AND ` + where + ` GROUP BY i.id ORDER BY json_extract(i.numbers, '$.episode')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	b, _ := json.Marshal(names)
	return string(b)
}

// The same for the 4K copy from a second Sonarr.
func TestFourKSwitchesOffTheSameEpisodes(t *testing.T) {
	l := officeLab(t, nil, []string{"tmdb"}, 9)
	uhd := &Snapshot{Kind: Sonarr, Via: ViaAPI, Folders: []Folder{{Path: "/tv4k"}}, QualityProfiles: []Profile{{ID: 2, Name: "Ultra-HD", Cutoff: "Remux-2160p"}},
		Titles: []Title{{SourceID: 1, Kind: "show", Name: "Cunk on Earth", Year: 2022, IDs: cunkSonarr, Path: "/tv4k/Cunk on Earth", Monitored: true, ProfileID: 2,
			Seasons: cunkSeasons, Numbering: cunkNumbering, EpisodesOff: []sources.EpisodeNumber{{Season: 4, Episode: 12}}}}}
	uhd.finish()
	saved, err := Save(context.Background(), l.st, 1, uhd)
	if err != nil {
		t.Fatal(err)
	}
	l.snaps = append(l.snaps, saved.ID)
	l.rules = append(l.rules, PathRule{From: "/tv4k", To: filepath.ToSlash(t.TempDir())})
	l.move(t, Choices{})
	if got, want := l.offNames(t, "v.four_k = 1 AND s.keep_up_to_date = 0"), `["The Deposition"]`; got != want {
		t.Errorf("switched off in 4K: %s, want %s", got, want)
	}
}

// A show already here on TMDB that is switched to TheTVDB keeps each file on
// its own episode.
func TestSwitchToTheTVDBKeepsFilesOnTheirEpisodes(t *testing.T) {
	l := officeLab(t, nil, []string{"tmdb"}, 12, 16)
	l.move(t, Choices{})
	id, _ := l.showID(t)
	held := func() map[string]string {
		rows, err := l.st.Read().Query(`SELECT f.relative_path, i.name FROM files f JOIN slots s ON s.file_id = f.id JOIN items i ON i.id = s.item_id WHERE i.kind = 'episode'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var p, n string
			if err := rows.Scan(&p, &n); err != nil {
				t.Fatal(err)
			}
			out[filepath.Base(p)] = n
		}
		return out
	}
	before := held()
	if len(before) != 2 {
		t.Fatalf("before the switch: %v", before)
	}
	l.mv.Library.Shows["tvdb"] = &manyShows{list: []metadata.Show{officeShow("tvdb")}}
	if _, err := shows.New(l.mv.Library).SwitchSource(context.Background(), id, "tvdb", domain.System); err != nil {
		t.Fatal(err)
	}
	after := held()
	for f, n := range before {
		if after[f] != n {
			t.Errorf("%s was on %q, after the switch it is on %q", f, n, after[f])
		}
	}
}
