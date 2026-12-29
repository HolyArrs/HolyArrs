package sources

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func insertTestTitle(t testing.TB, s *database.Store, ti *mediafiles.Title) int64 {
	t.Helper()
	var id int64
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		var err error
		id, err = database.Insert(tx, "titles", ti, domain.System)
		return err
	})
	if err != nil {
		t.Fatalf("insert title %q: %v", ti.Name, err)
	}
	return id
}

func TestOtherTitleRefsParityWithFullReader(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/api")
	sr := &Searcher{Store: f.s}
	ctx := context.Background()

	custom := "My Custom Movie"
	langEN := "en"
	langJA := "ja"
	overview := strings.Repeat("Long synopsis text. ", 20)

	// Active movie with CustomName, ProviderName, Aliases, Year, OriginalLanguage, Tags.
	insertTestTitle(t, f.s, &mediafiles.Title{
		Kind: "movie", GateDriver: "none", Name: custom, SortName: "my custom movie",
		CustomName: &custom, ProviderName: "Provider Movie Name",
		Year: ptr(2024), OriginalLanguage: &langEN, Overview: &overview,
		Aliases: []string{"Alt One", "Provider Movie Name", "Alt Two"}, Tags: []string{"4k", "favorite"},
		SourceIDs: map[string]string{"tmdb": "101"}, MetadataSource: "tmdb",
		NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{},
		WhyAdded: "by_hand", Artwork: []string{"/a.jpg", "/b.jpg"}, Status: "released", State: "active",
	})
	// Active show with nil Year, nil OriginalLanguage, empty ProviderName, empty Aliases/Tags.
	insertTestTitle(t, f.s, &mediafiles.Title{
		Kind: "show", GateDriver: "none", Name: "Untagged Show", SortName: "untagged show",
		Aliases: []string{}, Tags: []string{},
		SourceIDs: map[string]string{}, MetadataSource: "local",
		NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{},
		WhyAdded: "by_hand", Artwork: []string{}, Status: "running", State: "active",
	})
	// Active artist with OriginalLanguage and Tags.
	insertTestTitle(t, f.s, &mediafiles.Title{
		Kind: "artist", GateDriver: "none", Name: "Sample Artist", SortName: "sample artist",
		Year: ptr(1999), OriginalLanguage: &langJA,
		Aliases: []string{"Artist Alias"}, Tags: []string{"vinyl"},
		SourceIDs: map[string]string{}, MetadataSource: "musicbrainz",
		NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{"album"},
		WhyAdded: "by_hand", Artwork: []string{}, Status: "released", State: "active",
	})
	// Removed title (must be excluded).
	insertTestTitle(t, f.s, &mediafiles.Title{
		Kind: "movie", GateDriver: "none", Name: "Removed Movie", SortName: "removed movie",
		Aliases: []string{}, Tags: []string{},
		SourceIDs: map[string]string{}, MetadataSource: "local",
		NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{},
		WhyAdded: "by_hand", Artwork: []string{}, Status: "released", State: "removed",
	})
	// Excluded active title (matches excludeID).
	excludeID := insertTestTitle(t, f.s, &mediafiles.Title{
		Kind: "movie", GateDriver: "none", Name: "Excluded Movie", SortName: "excluded movie",
		Aliases: []string{}, Tags: []string{},
		SourceIDs: map[string]string{}, MetadataSource: "local",
		NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{},
		WhyAdded: "by_hand", Artwork: []string{}, Status: "released", State: "active",
	})
	// Simulate legacy NULL provider_name if schema allows it.
	if err := f.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE titles SET provider_name = NULL WHERE name = 'Untagged Show'`)
		return err
	}); err != nil {
		t.Fatalf("set null provider_name: %v", err)
	}

	full, err := database.Select[mediafiles.Title](ctx, f.s.Read(), "titles", "state = 'active' AND id != ?", excludeID)
	if err != nil {
		t.Fatalf("full select: %v", err)
	}
	want := titleRefs(full)
	got := sr.otherTitleRefs(ctx, excludeID)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("otherTitleRefs mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestNameSharedCallsLoaderLazily(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/api")
	sr := &Searcher{Store: f.s}
	ctx := context.Background()

	c, err := sr.loadSlot(ctx, f.slotID)
	if err != nil {
		t.Fatal(err)
	}
	ref := c.ref()

	loads := 0
	calls := 0
	var cached []mediafiles.TitleRef
	load := func() []mediafiles.TitleRef {
		calls++
		if loads == 0 {
			cached = sr.otherTitleRefs(ctx, c.ti.ID)
			loads++
		}
		return cached
	}

	// Rejected by sameArticle and looseBracket: loader must not run.
	for _, name := range []string{
		"[Grp] The Dune Part Two [BD][1080p][x264]",
		"[Grp] Dune Part Two [BD][1080p] [Returns]",
	} {
		p := parseItem(Item{Title: name, Protocol: "torrent", Size: 8 << 30}, releasename.Hints{})
		m := mediafiles.MatchRelease(p, []mediafiles.TitleRef{ref})
		if m.Title == nil {
			m = mediafiles.Match{Title: &ref, Conf: releasename.Guess}
		}
		_ = nameShared(p, m, load)
	}
	if calls != 0 || loads != 0 {
		t.Fatalf("loader called %d times (%d DB loads) for early-rejected candidates, want 0", calls, loads)
	}

	// Valid yearless candidates: loader runs lazily and executes DB query once.
	for _, name := range []string{
		"[Grp1] Dune Part Two [BD][1080p][x264]",
		"[Grp2] Dune Part Two [WEB][1080p][x265]",
		"[Grp3] Dune Part Two [Remux][2160p][HEVC]",
	} {
		p := parseItem(Item{Title: name, Protocol: "torrent", Size: 8 << 30}, releasename.Hints{})
		m := mediafiles.MatchRelease(p, []mediafiles.TitleRef{ref})
		if m.Title == nil {
			t.Fatalf("candidate %q did not match title ref", name)
		}
		got := nameShared(p, m, load)
		if got.Conf != releasename.Likely {
			t.Fatalf("candidate %q conf = %v, want Likely", name, got.Conf)
		}
	}
	if calls != 3 || loads != 1 {
		t.Fatalf("expected 3 loader calls and 1 DB load, got calls=%d loads=%d", calls, loads)
	}

	// judgeAll across 5 yearless candidates: all accepted without namesake, all rejected with one.
	c.searched = true
	all := []found{
		{src: domain.Source{ID: f.srcID}, item: Item{Title: "[G1] Dune Part Two [BD][1080p][x264]", Protocol: "torrent", Size: 8 << 30}},
		{src: domain.Source{ID: f.srcID}, item: Item{Title: "[G2] Dune Part Two [WEB][1080p][x264]", Protocol: "torrent", Size: 8 << 30}},
		{src: domain.Source{ID: f.srcID}, item: Item{Title: "[G3] Dune Part Two [BD][1080p][x265]", Protocol: "torrent", Size: 8 << 30}},
		{src: domain.Source{ID: f.srcID}, item: Item{Title: "[G4] Dune Part Two [WEB][1080p][x265]", Protocol: "torrent", Size: 8 << 30}},
		{src: domain.Source{ID: f.srcID}, item: Item{Title: "[G5] Dune Part Two [BD][1080p][x264]", Protocol: "torrent", Size: 8 << 30}},
	}
	_, vs, err := sr.judgeAll(ctx, c, all, true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range vs {
		if !v.Passed || !verdictHas(v, "the search was for this movie") {
			t.Fatalf("candidate %d unexpectedly refused without namesake: %+v", i, v.Reasons)
		}
	}
	insertTestTitle(t, f.s, &mediafiles.Title{
		Kind: "show", GateDriver: "none", Name: "Dune: Part Two", SortName: "dune part two", Year: ptr(2031),
		Aliases: []string{}, Tags: []string{}, SourceIDs: map[string]string{}, MetadataSource: "local",
		NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{},
		WhyAdded: "by_hand", Artwork: []string{}, Status: "released", State: "active",
	})
	_, vs, err = sr.judgeAll(ctx, c, all, true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range vs {
		if v.Passed || !verdictHas(v, "is also called that") {
			t.Fatalf("candidate %d unexpectedly passed with namesake: %+v", i, v.Reasons)
		}
	}
}

func BenchmarkOtherTitleRefs(b *testing.B) {
	f := seed(&testing.T{}, "http://127.0.0.1:1/api")
	sr := &Searcher{Store: f.s}
	ctx := context.Background()

	overview := strings.Repeat("Overview paragraph describing plot and cast. ", 30)
	artwork := []string{"/img/poster-1.jpg", "/img/poster-2.jpg", "/img/poster-3.jpg"}
	genres := []string{"Action", "Adventure", "Sci-Fi", "Drama"}
	directors := []string{"Director One", "Director Two"}
	err := f.s.Write(ctx, func(tx *sql.Tx) error {
		for i := range 500 {
			y := 1980 + (i % 45)
			lang := "en"
			ti := &mediafiles.Title{
				Kind: "movie", GateDriver: "none",
				Name: fmt.Sprintf("Benchmark Title %d", i), SortName: fmt.Sprintf("benchmark title %d", i),
				Year: &y, OriginalLanguage: &lang, Overview: &overview,
				Aliases: []string{fmt.Sprintf("Alt %d", i)}, Tags: []string{"hd"},
				SourceIDs:      map[string]string{"tmdb": fmt.Sprintf("%d", 1000+i), "imdb": fmt.Sprintf("tt%07d", i)},
				MetadataSource: "tmdb", NewPartsPolicy: "all", ReleaseGate: "released",
				MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: artwork,
				Genres: genres, Directors: directors, Status: "released", State: "active",
			}
			if _, err := database.Insert(tx, "titles", ti, domain.System); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}

	b.Run("FullSelect", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ts, err := database.Select[mediafiles.Title](ctx, f.s.Read(), "titles", "state = 'active' AND id != ?", 1)
			if err != nil {
				b.Fatal(err)
			}
			if len(titleRefs(ts)) == 0 {
				b.Fatal("empty refs")
			}
		}
	})

	b.Run("SlimProjection", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(sr.otherTitleRefs(ctx, 1)) == 0 {
				b.Fatal("empty refs")
			}
		}
	})
}

// A read that failed says nothing about who else has the name, so the Release
// stays for a person and the next one reads again.
func TestNameSharedWhenTheReadFails(t *testing.T) {
	f := seed(t, "http://127.0.0.1:1/api")
	sr := &Searcher{Store: f.s}
	c, err := sr.loadSlot(context.Background(), f.slotID)
	if err != nil {
		t.Fatal(err)
	}
	p := parseItem(Item{Title: "[G1] Dune Part Two [BD][1080p][x264]", Protocol: "torrent", Size: 8 << 30}, releasename.Hints{})
	guess := mediafiles.MatchRelease(p, []mediafiles.TitleRef{c.ref()})
	stopped, stop := context.WithCancel(context.Background())
	stop()
	for _, step := range []struct {
		ctx  context.Context
		want releasename.Conf
	}{{stopped, releasename.Guess}, {context.Background(), releasename.Likely}} {
		got := nameShared(p, guess, func() []mediafiles.TitleRef { return sr.otherTitleRefs(step.ctx, c.ti.ID) })
		if got.Conf != step.want {
			t.Errorf("read error %v: conf %v, want %v", step.ctx.Err(), got.Conf, step.want)
		}
	}
}
