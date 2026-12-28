package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

const (
	twinArtist = "a0000000-0000-0000-0000-000000000011"
	restArtist = "a0000000-0000-0000-0000-000000000012"
)

func makeDirs(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(root, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func dirsIn(t *testing.T, root string) string {
	t.Helper()
	ents, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), ".holy") {
			names = append(names, e.Name())
		}
	}
	return strings.Join(names, " | ")
}

// An artist added without a folder of its own choice uses the one folder on
// disk that has its name, however that is spelled, and no folder that may be
// another artist's.
func TestAddArtistFindsItsFolder(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, artist string
		disk         string // folders on disk, separated by ";"
		want         string
	}{
		{"dots", "Lab Band", "Lab.Band", "Lab.Band"},
		{"letter case", "Lab Band", "LAB band", "LAB band"},
		{"accents", "Björk", "Bjork", "Bjork"},
		{"and", "Simon & Garfunkel", "Simon and Garfunkel", "Simon and Garfunkel"},
		{"The at the end", "The Beatles", "Beatles, The", "Beatles, The"},
		{"a number that looks like a year", "The 1975", "the 1975", "the 1975"},
		{"the folder the naming setup makes comes first", "Lab Band", "Lab.Band;Lab Band", "Lab Band"},
		{"two fit", "Lab Band", "Lab.Band;LAB BAND", "Lab Band"},
		{"without The", "The Beat", "Beat", "The Beat"},
		{"with The", "Beat", "The Beat;Beat, The;A Beat", "Beat"},
		{"named apart", "Nirvana", "Nirvana (UK);Nirvana [60s]", "Nirvana"},
		{"named apart by a year", "Nirvana", "Nirvana (1967);Nirvana 1967", "Nirvana"},
		{"another number", "Boyz II Men", "Boyz 2 Men", "Boyz II Men"},
		{"letters apart", "MIA", "M.I.A.", "MIA"},
		{"a short name without its mark", "Mø", "Mo", "Mø"},
		{"a short name without its sign", "A+", "A", "A+"},
		{"a short name in other case", "U2", "u2", "u2"},
		{"only signs", "!!!", "---", "!!!"},
		{"a hidden folder", "Trash", ".Trash", "Trash"},
		{"a folder of the server", "Recycle", "#recycle", "Recycle"},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, s, fm, lf := musicService(t)
			fm.artists[labArtist] = metadata.Artist{MBID: labArtist, Name: c.artist, Type: "group", Status: "running"}
			makeDirs(t, lf.Path, strings.Split(c.disk, ";")...)
			before := dirsIn(t, lf.Path)
			id, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{}, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			if got := mainFolderOf(t, s, id); got != c.want {
				t.Errorf("folder %q, want %q", got, c.want)
			}
			if after := dirsIn(t, lf.Path); after != before {
				t.Errorf("on disk %s, was %s", after, before)
			}
		})
	}
}

// Every add without a folder of its own looks for one: by hand, by a request
// and by an import. One that brings its folder keeps that name.
func TestAddArtistWaysIn(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		why   string
		adopt *MusicAdoption
		want  string
	}{
		{"by_hand", nil, "Lab.Band"},
		{"ask", nil, "Lab.Band"},
		{"import", nil, "Lab.Band"},
		{"import", &MusicAdoption{}, "Lab.Band"},
		{"import", &MusicAdoption{FolderName: "Old App Name"}, "Old App Name"},
	} {
		svc, s, _, lf := musicService(t)
		makeDirs(t, lf.Path, "Lab.Band")
		id, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{WhyAdded: c.why, Adopt: c.adopt}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if got := mainFolderOf(t, s, id); got != c.want {
			t.Errorf("%s %+v: folder %q, want %q", c.why, c.adopt, got, c.want)
		}
	}
}

// A folder of another artist is never taken, whether that artist is in the
// Library or was deleted with its files kept.
func TestAddArtistTakesNobodyElsesFolder(t *testing.T) {
	ctx := context.Background()
	for _, remove := range []bool{false, true} {
		svc, s, fm, lf := musicService(t)
		fm.artists[twinArtist] = metadata.Artist{MBID: twinArtist, Name: "Lab Band", Type: "group", Status: "running", Disambiguation: "another one"}
		makeDirs(t, lf.Path, "Lab.Band")
		first, _, err := svc.AddArtist(ctx, twinArtist, ArtistAddOptions{WhyAdded: "import", Adopt: &MusicAdoption{FolderName: "Lab.Band"}}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if remove {
			if _, err := svc.Remove(ctx, first, RemoveChoice{}, true, domain.System); err != nil {
				t.Fatal(err)
			}
		}
		id, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if got := mainFolderOf(t, s, id); got != "Lab Band" {
			t.Errorf("deleted %v: folder %q", remove, got)
		}
	}
}

// An artist deleted with its files kept gets its old folder back while the name
// fits and nobody else has it, added by hand as a new title or by an import that
// brings the old row back.
func TestAddArtistAgainAfterADelete(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, artist string
		old          string // the folder it had
		gone         bool   // that folder is not on disk any more
		more         string // another folder on disk at the second add
		taken        bool   // another artist has since taken the folder
		twin         bool   // another artist of that name has the folder of the naming setup
		merged       bool   // MusicBrainz gave the artist another id since
		other        bool   // the second add is another artist of that name
		change       string // to the first artist, before it is deleted
		want         string
	}{
		{name: "same name", artist: "Lab Band", old: "Lab.Band", want: "Lab.Band"},
		{name: "without The", artist: "The Lab", old: "Lab", want: "Lab"},
		{name: "with more words", artist: "Lab Band", old: "Lab Band (2010)", want: "Lab Band (2010)"},
		{name: "a name that no longer fits", artist: "Lab Band", old: "Someone Else", want: "Lab Band"},
		{name: "a folder that is gone", artist: "Lab Band", old: "Lab.Band", gone: true, want: "Lab Band"},
		{name: "a free folder beside it", artist: "Lab Band", old: "Lab.Band", more: "LAB BAND", want: "LAB BAND"},
		{name: "the folder of the naming setup beside it", artist: "Lab Band", old: "Lab.Band", more: "Lab Band", want: "Lab Band"},
		{name: "taken since", artist: "Lab Band", old: "Lab.Band", taken: true, want: "Lab Band"},
		{name: "a twin in the folder of the naming setup", artist: "Lab Band", old: "Lab.Band", twin: true, want: "Lab.Band"},
		{name: "merged since", artist: "Lab Band", old: "Lab.Band", merged: true, want: "Lab.Band"},
		{name: "another artist without The", artist: "The Lab", old: "Lab", other: true, want: "The Lab"},
		{name: "a shared folder", artist: "Lab Band", old: "Lab.Band", want: "Lab Band",
			change: "UPDATE versions SET shared_folder = 1 WHERE title_id = ?"},
	} {
		for _, why := range []string{"by_hand", "import"} {
			t.Run(c.name+" "+why, func(t *testing.T) {
				svc, s, fm, lf := musicService(t)
				a := metadata.Artist{MBID: labArtist, Name: c.artist, Type: "group", Status: "running"}
				fm.artists[labArtist] = a
				fm.artists[restArtist] = metadata.Artist{MBID: restArtist, Name: "The Rest", Type: "group", Status: "running"}
				a.MBID = twinArtist
				fm.artists[twinArtist] = a
				makeDirs(t, lf.Path, c.old)
				keep := func(mbid string) int64 {
					t.Helper()
					id, _, err := svc.AddArtist(ctx, mbid, ArtistAddOptions{WhyAdded: "import", Adopt: &MusicAdoption{FolderName: c.old}}, domain.System)
					if err != nil {
						t.Fatal(err)
					}
					return id
				}
				first := keep(labArtist)
				if c.change != "" {
					if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec(c.change, first); return err }); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := svc.Remove(ctx, first, RemoveChoice{}, true, domain.System); err != nil {
					t.Fatal(err)
				}
				if c.taken {
					keep(restArtist)
				}
				if c.twin {
					makeDirs(t, lf.Path, c.artist)
					if _, _, err := svc.AddArtist(ctx, twinArtist, ArtistAddOptions{}, domain.System); err != nil {
						t.Fatal(err)
					}
				}
				if c.gone {
					if err := os.Remove(filepath.Join(lf.Path, c.old)); err != nil {
						t.Fatal(err)
					}
				}
				if c.more != "" {
					makeDirs(t, lf.Path, c.more)
				}
				if c.merged {
					fm.artists[labArtist] = a // the old id answers the new one
				}
				mbid := labArtist
				if c.other {
					mbid = twinArtist
				}
				id, _, err := svc.AddArtist(ctx, mbid, ArtistAddOptions{WhyAdded: why}, domain.System)
				if err != nil {
					t.Fatal(err)
				}
				if back := id == first; back != (why == "import" && !c.other) {
					t.Errorf("title %d, first %d", id, first)
				}
				if got := mainFolderOf(t, s, id); got != c.want {
					t.Errorf("folder %q, want %q", got, c.want)
				}
			})
		}
	}
}

// Folders of one Library folder say nothing about another.
func TestAddArtistLooksInItsOwnLibraryFolder(t *testing.T) {
	ctx := context.Background()
	svc, s, _, lf := musicService(t)
	two, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: "music", Label: "More music"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	makeDirs(t, two.Path, "Lab.Band")
	add := func(lfID int64, want string) {
		t.Helper()
		id, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{LibraryFolderID: lfID}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if got := mainFolderOf(t, s, id); got != want {
			t.Errorf("folder %q, want %q", got, want)
		}
		if _, err := svc.Remove(ctx, id, RemoveChoice{}, true, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	add(lf.ID, "Lab Band")
	add(two.ID, "Lab.Band")
	add(lf.ID, "Lab Band")
	add(two.ID, "Lab.Band")
}

// The music in the folder found is on its tracks after the scan, at the first
// add and when the artist is deleted with its files kept and added again.
func TestAddArtistAgainFindsItsMusic(t *testing.T) {
	ctx := context.Background()
	svc, s, _, lf := musicService(t)
	song := filepath.Join(lf.Path, "Lab.Band", "Middle (2018)", "01 - Song m1.mp3")
	writeFile(t, song, "audio")
	for run := range 3 {
		id, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{}, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RefreshArtist(ctx, id, domain.System, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RescanTitle(ctx, id, domain.System); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := s.Read().QueryRow("SELECT count(*) FROM slots WHERE file_id IS NOT NULL AND state != 'removed' AND version_id IN (SELECT id FROM versions WHERE title_id = ?)", id).Scan(&n); err != nil || n != 1 {
			t.Errorf("run %d: %d tracks have a file (%v), want 1", run, n, err)
		}
		if _, err := svc.Remove(ctx, id, RemoveChoice{}, true, domain.System); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(song); err != nil {
			t.Fatal(err)
		}
	}
}

// The Library folder is listed while others can write, and not at all for an
// artist that is refused or brings its folder.
func TestAddArtistListsOutsideTheWrite(t *testing.T) {
	ctx := context.Background()
	svc, s, fm, _ := musicService(t)
	fm.artists[twinArtist] = metadata.Artist{MBID: twinArtist, Name: "Twin", Type: "group", Status: "running"}
	fm.artists[restArtist] = metadata.Artist{MBID: restArtist, Name: "The Rest", Type: "group", Status: "running"}
	listed := 0
	was := listForAdd
	t.Cleanup(func() { listForAdd = was })
	listForAdd = func(root, want string) FolderList {
		listed++
		if err := s.Write(ctx, func(*sql.Tx) error { return nil }); err != nil {
			t.Error(err)
		}
		return was(root, want)
	}
	if _, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{}, domain.System); err != nil || listed != 1 {
		t.Fatalf("listed %d times, err %v", listed, err)
	}
	var dup *ArtistAlreadyAddedError
	if _, _, err := svc.AddArtist(ctx, labArtist, ArtistAddOptions{}, domain.System); !errors.As(err, &dup) {
		t.Fatalf("already added: %v", err)
	}
	execAll(t, s, `INSERT INTO never_add (created_at, created_by, updated_at, updated_by, kind, source_ids, name) VALUES ('t','{}','t','{}','artist','{"musicbrainz":"`+twinArtist+`"}','x')`)
	if _, _, err := svc.AddArtist(ctx, twinArtist, ArtistAddOptions{}, domain.System); !errors.Is(err, ErrArtistNeverAdd) {
		t.Fatalf("never add: %v", err)
	}
	if _, _, err := svc.AddArtist(ctx, restArtist, ArtistAddOptions{WhyAdded: "import", Adopt: &MusicAdoption{FolderName: "Rest"}}, domain.System); err != nil {
		t.Fatal(err)
	}
	if listed != 1 {
		t.Fatalf("listed %d times", listed)
	}
}
