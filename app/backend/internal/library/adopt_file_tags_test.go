package library

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

func taggedFiles(t *testing.T, files map[string]int) string {
	t.Helper()
	root := t.TempDir()
	for name, size := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A folder without an id tag is looked up by the tag on its movie file.
func TestFileNameIDTag(t *testing.T) {
	for _, tc := range []struct {
		folder, want string
		files        map[string]int
	}{
		{"8½ (1963)", " {tmdb-422}", map[string]int{"8½ (1963) {tmdb-422} [Bluray-1080p].mp4": 10}},
		{"Tony (2010)", " {tmdb-32904}", map[string]int{"Tony (2010) {tmdb-32904} {edition-Uncut}[Bluray-1080p].mp4": 10}},
		{"Heat (1995)", " {tmdb-949}", map[string]int{"Heat [imdbid-tt0113277] [tmdbid-949].mkv": 10}},
		{"Heat (1995)", " {imdb-tt0113277}", map[string]int{"Heat [imdb-tt0113277].mkv": 10}},
		// The File decides: the biggest video that is no extra.
		{"Heat (1995)", " {tmdb-949}", map[string]int{"Heat {tmdb-949}.mkv": 20, "Other {tmdb-1}.mkv": 10, "Featurettes/Making {tmdb-2}.mkv": 30}},
		{"Heat (1995)", "", map[string]int{"Heat.mkv": 20, "Other {tmdb-1}.mkv": 10}},
		// No brackets, no tag; a folder's own tag wins; extras only.
		{"Heat (1995)", "", map[string]int{"Heat tmdb 949.mkv": 10}},
		{"Heat (1995) {tmdb-5}", "", map[string]int{"Heat {tmdb-949}.mkv": 10}},
		{"Heat (1995)", "", map[string]int{"Trailers/Heat {tmdb-949}.mkv": 10}},
		{"Genre/Heat (1995)", " {tmdb-949}", map[string]int{"Heat {tmdb-949}.mkv": 10}},
	} {
		files := map[string]int{}
		for name, size := range tc.files {
			files[tc.folder+"/"+name] = size
		}
		if got := taggedLookup(taggedFiles(t, files), tc.folder); got != tc.folder+tc.want {
			t.Errorf("%s %v: looked up as %q", tc.folder, tc.files, got)
		}
	}
}

// The reporter's folders: the file's tag decides, a tag nobody knows falls
// back to the name, and [REC]² keeps [REC].
func TestScanByFileNameIDTag(t *testing.T) {
	md := &metadata.Static{Movies: []metadata.Movie{
		{Name: "The Rats: A Witcher Tale", Year: 2025, IDs: map[string]string{"tmdb": "1"}},
		{Name: "RATS!", Year: 2025, IDs: map[string]string{"tmdb": "1208022"}},
	}}
	root := taggedFiles(t, map[string]int{
		"RATS! (2025)/RATS! (2025) {tmdb-1208022} [Bluray-1080p].mp4": 10,
		"Gone (2025)/RATS! {tmdb-999999999}.mp4":                      10,
	})
	_, _, ms, err := matchCandidate(context.Background(), md, taggedLookup(root, "RATS! (2025)"))
	if err != nil || len(ms) != 1 || ms[0].TMDB != "1208022" {
		t.Fatalf("%+v %v", ms, err)
	}
	name, year, _, err := matchCandidate(context.Background(), md, taggedLookup(root, "Gone (2025)"))
	if err != nil || name != "Gone" || year != 2025 {
		t.Fatalf("%q %d %v", name, year, err)
	}
	if name, year := FolderName("[REC]² (2009)"); name != "[REC] ²" || year != 2009 {
		t.Fatalf("%q %d", name, year)
	}
}

// Two movies of one name and year: the one already in the Library is offered,
// as a copy. With none or both there, the order stays.
func TestLibraryBreaksTie(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	md := &metadata.Static{Movies: []metadata.Movie{
		{Name: "Tony", Year: 2010, IDs: map[string]string{"tmdb": "502304"}},
		{Name: "Tony", Year: 2010, IDs: map[string]string{"tmdb": "32904"}},
	}}
	main := addFolder(t, s)
	second, err := AddFolder(ctx, s, FolderInput{Path: t.TempDir(), Kind: "movie", Label: "Drive 2"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{main.Path, second.Path} {
		writeFile(t, filepath.Join(f, "Tony (2010)", "Tony.2010.1080p.BluRay.mkv"), "t")
	}
	scan := func(folder int64) AdoptCandidate {
		p, err := PlanAdopt(ctx, s.Read(), md, folder)
		if err != nil {
			t.Fatal(err)
		}
		return byFolder(p)["Tony (2010)"]
	}
	if c := scan(second.ID); c.Status != "unsure" || c.Match.TMDB != "502304" {
		t.Fatalf("none in the Library: %+v", c)
	}
	svc := &Service{Store: s, Metadata: md, Now: func() time.Time { return now }}
	if res, _ := svc.Adopt(ctx, main.ID, []AdoptChoice{{Folder: "Tony (2010)", TMDB: "32904"}}, domain.System); res[0].Error != "" {
		t.Fatalf("adopt %+v", res)
	}
	c := scan(second.ID)
	if c.Status != "version" || c.Match.TMDB != "32904" || len(c.Others) != 1 || c.Others[0].TMDB != "502304" {
		t.Fatalf("one in the Library: %+v", c)
	}
	// A copy still waiting for its file in the scanned folder is what the
	// folder brings; a copy with a file there makes it an extra copy.
	copyOf := func(title int64, label string) *mediafiles.Version {
		v := versionsOf(t, s, title)[0]
		v.ID, v.IsMain, v.FourK, v.LibraryFolderID, v.FolderName, v.Label = 0, false, false, second.ID, "", label
		return &v
	}
	wait := copyOf(c.TitleID, PlainCopyLabel)
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := database.Insert(tx, "versions", wait, domain.System); return err }); err != nil {
		t.Fatal(err)
	}
	if c := scan(second.ID); c.Match.TMDB != "32904" {
		t.Fatalf("waiting copy: %+v", c)
	}
	// Both in the Library: the order stays.
	writeFile(t, filepath.Join(main.Path, "Tony Two (2010)", "Tony.2010.720p.mkv"), "o")
	if res, _ := svc.Adopt(ctx, main.ID, []AdoptChoice{{Folder: "Tony Two (2010)", TMDB: "502304"}}, domain.System); res[0].Error != "" {
		t.Fatalf("adopt the other %+v", res)
	}
	// The first result has a copy in the scanned folder, the second none
	// there: the order still stays.
	other, err := TitleByTMDB(ctx, s.Read(), "502304")
	if err != nil {
		t.Fatal(err)
	}
	full := copyOf(other, "Drive 2")
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM versions WHERE id = ?", wait.ID); err != nil {
			return err
		}
		_, err := database.Insert(tx, "versions", full, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if c := scan(second.ID); c.Match.TMDB != "502304" {
		t.Fatalf("both in the Library: %+v", c)
	}
}
