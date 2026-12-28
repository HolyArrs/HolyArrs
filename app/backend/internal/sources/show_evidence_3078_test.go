package sources

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// twoShows is the show searched and another of the same name whose season 1
// has the episode names given, all searched for by hand.
func twoShows(t *testing.T, ours, theirs [3]string) (showFix, *Searcher, showSet) {
	t.Helper()
	f := seedShow(t, (&tvServer{answer: func(url.Values) []string { return nil }}).start(t), nil)
	addNamesake(t, f, "Copper Valley", 2001)
	const other = "(SELECT id FROM titles WHERE name = 'Copper Valley' AND year = 2001)"
	for i := range 3 {
		n := string(rune('1' + i))
		if theirs[i] != "" {
			exec(t, f.fixture, `INSERT INTO items (title_id, kind, numbers, name, source_ids, created_at, created_by, updated_at, updated_by)
				SELECT `+other+`, 'episode', numbers, ?, '{}', created_at, created_by, updated_at, updated_by FROM items WHERE id = ?`, theirs[i], f.items["S01E0"+n])
		}
		exec(t, f.fixture, "UPDATE items SET name = ? WHERE id = ?", ours[i], f.items["S01E0"+n])
	}
	sr := &Searcher{Store: f.s}
	set, err := sr.loadShow(context.Background(), mustTitle(t, f), mustVersion(t, f))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range f.slots {
		set.target[id] = true
	}
	return f, sr, set
}

// doubtOf judges one release and gives the reason it may be another show's.
func doubtOf(t *testing.T, sr *Searcher, set showSet, it found) string {
	t.Helper()
	it.item.Size, it.item.Protocol, it.item.Seeders = 1200<<20, "torrent", ptr(50)
	_, vs, err := sr.judgeShow(context.Background(), set, []found{it}, true, false, sr.showRules(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range vs[0].Reasons {
		if r.Effect == "fail" && (r.Rule == "namesake" || r.Rule == sourceIDRule) {
			return r.Detail
		}
	}
	return ""
}

// The episode's name tells two shows of one name apart, also against the
// Source's id; where it can't be sure the release waits.
func TestEpisodeNameTellsNamesakesApart(t *testing.T) {
	ours := [3]string{"The Handsome Swordsman of Legend", "Hope for Tomorrow Morning", "For the Title of Strongest: A New Conflict"}
	theirs := [3]string{"Prologue to a Long Road", "On the East Sea Road", "Something Else Entirely"}
	const s, end = "Copper.Valley.", ".1080p.WEB-DL.H.264-JOD"
	for _, c := range []struct {
		name   string
		theirs [3]string
		tvdb   int
		want   string // "" when it is taken
	}{
		{"S01E02.Hope.for.Tomorrow.Morning", theirs, 0, ""},
		{"S01E02.Hope.for.Tomorrow.Morning", theirs, 777, ""}, // name and number against a wrong id
		{"S01E02.On.the.East.Sea.Road", theirs, 0, "its episode name is that of S01E02 of Copper Valley (2001)"},
		{"S01E02.On.the.East.Sea.Road", theirs, 4242, "its episode name"}, // the id is wrong
		{"S01E02.For.the.Title.of.Strongest", theirs, 0, ""},              // numbered one lower
		{"S01E02.For.the.Title.of.Strongest", theirs, 777, "the Source's id for it is that of Copper Valley (2001)"},
		{"S01E02.For.the.Title.of.Strongest", [3]string{theirs[0], "", theirs[2]}, 0, "2 shows are called"},       // the other's list may be old
		{"S01E02.For.the.Title.of.Strongest", [3]string{theirs[0], "TBA", theirs[2]}, 0, "2 shows are called"},    // nor known yet
		{"S01E02.Hope.for.Tomorrow.Morning", [3]string{theirs[0], "アナ×デ×ワナ", theirs[2]}, 0, "2 shows are called"}, // can't be compared
		{"S01E02.Hope.for.Tomorrow.Morning", [3]string{theirs[0], ours[1], theirs[2]}, 0, "2 shows are called"},   // a remake
		{"S01E02.Hope.for.Tomorrow.Morning", [3]string{theirs[0], theirs[1], ours[1]}, 0, "2 shows are called"},   // the same name at another number
		{"S01E02.Hope.for.Tomorrow.Morning", [3]string{theirs[0], ours[1], theirs[2]}, 4242, ""},                  // the id settles it
		{"S01E02.Words.of.No.Episode", theirs, 0, "2 shows are called"},
		{"S01E02.v2", theirs, 0, "2 shows are called"},
		{"S01E02", theirs, 777, "the Source's id for it is that of Copper Valley (2001)"},
		{"S01", theirs, 0, "2 shows are called"},
	} {
		_, sr, set := twoShows(t, ours, c.theirs)
		got := doubtOf(t, sr, set, found{item: Item{Title: s + c.name + end, TVDB: c.tvdb}})
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s with %q, id %d: %q, want %q", c.name, c.theirs[1], c.tvdb, got, c.want)
		}
	}
}

func TestOtherShowsID(t *testing.T) {
	names := [3]string{"One Morning in Copper Valley", "Two Mornings in Copper Valley", "Three Mornings in Copper Valley"}
	f, sr, set := twoShows(t, names, names)
	item := Item{Title: "Copper.Valley.S01E02.1080p.WEB-DL.H.264-JOD", TVDB: 777}
	why := doubtOf(t, sr, set, found{item: item})
	if !strings.Contains(why, "is that of Copper Valley (2001)") {
		t.Fatalf("the other show's id: %q", why)
	}
	// Judged again after a failed download it has no id; the reason was kept.
	rel := domain.Release{Name: item.Title, Verdict: map[string]any{"reasons": []any{map[string]any{"rule": sourceIDRule, "effect": "fail", "detail": why}}}}
	again := foundAgain(rel, domain.Source{})
	if got := doubtOf(t, sr, set, again); got != why {
		t.Errorf("judged again: %q", got)
	}
	// A show with no id of that kind may well be the one the id is of.
	set.ti.SourceIDs = map[string]string{}
	if got := doubtOf(t, sr, set, found{item: item}); !strings.Contains(got, "2 shows are called") {
		t.Errorf("no id of its own: %q", got)
	}

	// Only the id says this show, and the name is another show's own.
	addNamesake(t, f, "Copper Valley Reflection", 2001)
	refl := found{item: Item{Title: "Copper.Valley.Reflection.S01E01.1080p.AAC.2.0", TVDB: 4242}}
	set.ti.SourceIDs = map[string]string{"tvdb": "4242"}
	if got := doubtOf(t, sr, set, refl); !strings.Contains(got, "its name is that of Copper Valley Reflection (2001)") {
		t.Errorf("a wrong id over another show's name: %q", got)
	}
	refl.item.Title = "Kupfertal.S01E01.1080p.AAC.2.0"
	if got := doubtOf(t, sr, set, refl); got != "" {
		t.Errorf("a name of no show in the Library: %q", got)
	}
}

// With both shows wanted, a feed tells them apart by the Source's id.
func TestFeedTellsNamesakesByID(t *testing.T) {
	refs := []mediafiles.TitleRef{
		{ID: 1, Name: "Copper Valley", Year: 2015, Kind: "show", SourceIDs: map[string]string{"tvdb": "4242", "imdb": "tt0123"}},
		{ID: 2, Name: "Copper Valley", Year: 2001, Kind: "show", SourceIDs: map[string]string{"tvdb": "777"}},
		{ID: 3, Name: "Other Hills", Year: 2001, Kind: "show", SourceIDs: map[string]string{"tvdb": "888"}},
	}
	for _, c := range []struct {
		it   Item
		want int64
	}{
		{Item{Title: "Copper.Valley.S01E02.1080p.WEB-JOD"}, 0},
		{Item{Title: "Copper.Valley.S01E02.1080p.WEB-JOD", TVDB: 777}, 2},
		{Item{Title: "Copper.Valley.S01E02.1080p.WEB-JOD", IMDb: "123"}, 1},
		{Item{Title: "Copper.Valley.S01E02.1080p.WEB-JOD", TVDB: 888}, 0},
		{Item{Title: "Copper.Valley.2001.S01E02.1080p.WEB-JOD", TVDB: 4242}, 2},
		{Item{Title: "Something.Else.S01E02.1080p.WEB-JOD", TVDB: 777}, 0},
	} {
		got := int64(0)
		if m := matchFeedItem(c.it, slices.Clone(refs), true, false); m.Title != nil {
			got = m.Title.ID
		}
		if got != c.want {
			t.Errorf("%s with ids %d %q: show %d, want %d", c.it.Title, c.it.TVDB, c.it.IMDb, got, c.want)
		}
	}
}
