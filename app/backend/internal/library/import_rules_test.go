package library

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// TestImportPickRulesAgain: importing the same profile again updates the
// Pick rules and traits in place (keeping the tags set here), a name taken
// by other Pick rules gets the app added, and imported traits keep their
// tests read-only.
func TestImportPickRulesAgain(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	if _, err := CreatePickRules(ctx, st, PickRulesInput{Name: "HD", Kinds: []string{"movie"}, Body: mediafiles.GoodEveryday()}, domain.System); err != nil {
		t.Fatal(err)
	}
	in := ImportRulesInput{App: "radarr", ProfileKey: "radarr:host:1", Name: "HD", Kinds: []string{"movie"}, Body: mediafiles.GoodEveryday(),
		Traits: []ImportedTrait{{SourceID: "radarr:host:5", Name: "x265", Specs: []mediafiles.OwnSpec{{Name: "x265", Kind: "name", Value: "x265"}}, Points: 50}}}
	first, err := ImportPickRules(ctx, st, in, domain.System)
	if err != nil || !first.Created || first.PickRules.Name != "HD (radarr)" || len(first.NewTraits) != 1 {
		t.Fatalf("first %+v %v", first, err)
	}
	b := first.PickRules.Body
	b.Tags = []string{"4k"}
	if _, err := UpdatePickRules(ctx, st, first.PickRules.ID, PickRulesInput{Name: first.PickRules.Name, Kinds: first.PickRules.Kinds, Body: b}, domain.System); err != nil {
		t.Fatal(err)
	}
	in.Traits[0].Points = 80
	again, err := ImportPickRules(ctx, st, in, domain.System)
	if err != nil || again.Created || again.PickRules.ID != first.PickRules.ID || len(again.NewTraits) != 0 || again.Updated != 1 {
		t.Fatalf("again %+v %v", again, err)
	}
	if tags := again.PickRules.Body.Tags; len(tags) != 1 || tags[0] != "4k" || again.PickRules.Body.Traits[0].Points != 80 {
		t.Fatalf("again body %+v", again.PickRules.Body)
	}
	ts, _ := database.Select[mediafiles.OwnTrait](ctx, st.Read(), "own_traits", "source = 'import'")
	if len(ts) != 1 {
		t.Fatalf("%d imported traits", len(ts))
	}
	if _, err := UpdateOwnTrait(ctx, st, ts[0].ID, OwnTraitInput{Name: "X", Match: "name", Terms: []string{"x"}}, domain.System); err == nil {
		t.Fatal("an imported trait's tests were changed")
	}

	// A name of your own stays when the same format is imported again, and
	// the Pick rules keep their points on it.
	renamed, err := RenameOwnTrait(ctx, st, ts[0].ID, " HEVC ", domain.System)
	if err != nil || renamed.Name != "HEVC" || renamed.ID != ts[0].ID || len(renamed.Specs) != 1 || renamed.Source != "import" {
		t.Fatalf("rename %+v %v", renamed, err)
	}
	third, err := ImportPickRules(ctx, st, in, domain.System)
	if err != nil || len(third.NewTraits) != 0 || third.PickRules.Body.Traits[0].Trait != mediafiles.OwnTraitKey(ts[0].ID) {
		t.Fatalf("third %+v %v", third, err)
	}
	if kept, _ := database.Select[mediafiles.OwnTrait](ctx, st.Read(), "own_traits", "source = 'import'"); len(kept) != 1 || kept[0].Name != "HEVC" {
		t.Fatalf("after import %+v", kept)
	}
}

// TestPushedTraitKeepsYourName: a format an app sends again through the arr
// API updates its tests and leaves the name you gave it; names stay unique.
func TestPushedTraitKeepsYourName(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	t.Cleanup(func() { mediafiles.SetOwnTraits(nil) })
	specs := func(v string) []mediafiles.OwnSpec { return []mediafiles.OwnSpec{{Name: v, Kind: "name", Value: v}} }
	id, err := SavePushedTrait(ctx, st, "sonarr", "sonarr:1", "Remux (shows)", specs("remux"), domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateOwnTrait(ctx, st, OwnTraitInput{Name: "Taken", Match: "name", Terms: []string{"x"}}, domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := RenameOwnTrait(ctx, st, id, "taken", domain.System); !errors.Is(err, ErrOwnTraitName) {
		t.Fatalf("taken name: %v", err)
	}
	if _, err := RenameOwnTrait(ctx, st, id, "  ", domain.System); err == nil {
		t.Fatal("a blank name was saved")
	}
	if _, err := RenameOwnTrait(ctx, st, id, "Remux", domain.System); err != nil {
		t.Fatal(err)
	}
	if _, err := SavePushedTrait(ctx, st, "sonarr", "sonarr:1", "Remux (shows)", specs("bdremux"), domain.System); err != nil {
		t.Fatal(err)
	}
	var got mediafiles.OwnTrait
	if err := database.Get(ctx, st.Read(), "own_traits", id, &got); err != nil || got.Name != "Remux" || got.Specs[0].Value != "bdremux" {
		t.Fatalf("after push %+v %v", got, err)
	}
}

// An import carries a profile's release word lists as name traits: the
// ignored words go into Never and the required words into Must have, both
// as imported traits that keep their tests, and a second import updates
// them in place instead of adding more.
func TestImportPickRulesWithWordLists(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	in := ImportRulesInput{App: "sonarr", ProfileKey: "sonarr:host:1", Name: "HD", Kinds: []string{"show"}, Body: mediafiles.GoodEveryday(),
		Words: []ImportedWords{
			{SourceID: "sonarr:host:rw7:ignored", Name: "Block AI Upscales (must not contain)", Never: true,
				Specs: []mediafiles.OwnSpec{{Name: "ai upscale", Kind: "name", Value: `ai[ ._-]upscale`}}},
			{SourceID: "sonarr:host:rw7:required", Name: "Block AI Upscales (must contain)",
				Specs: []mediafiles.OwnSpec{{Name: "x265", Kind: "name", Value: `x265`}}},
		}}
	first, err := ImportPickRules(ctx, st, in, domain.System)
	if err != nil || !first.Created || len(first.NewTraits) != 2 {
		t.Fatalf("first %+v %v", first, err)
	}
	b := first.PickRules.Body
	neverKey, mustKey := mediafiles.OwnTraitKey(first.NewTraits[0]), mediafiles.OwnTraitKey(first.NewTraits[1])
	if !slices.Contains(b.Never, neverKey) || slices.Contains(b.MustHave, neverKey) {
		t.Errorf("ignored words are not only in Never: never %v must %v", b.Never, b.MustHave)
	}
	if !slices.Contains(b.MustHave, mustKey) || slices.Contains(b.Never, mustKey) {
		t.Errorf("required words are not only in Must have: never %v must %v", b.Never, b.MustHave)
	}
	again, err := ImportPickRules(ctx, st, in, domain.System)
	if err != nil || again.Created || len(again.NewTraits) != 0 || again.Updated != 2 {
		t.Fatalf("again %+v %v", again, err)
	}
	if !slices.Equal(again.PickRules.Body.Never, b.Never) || !slices.Equal(again.PickRules.Body.MustHave, b.MustHave) {
		t.Errorf("repeat import changed the lists: %+v", again.PickRules.Body)
	}
	if ts, _ := database.Select[mediafiles.OwnTrait](ctx, st.Read(), "own_traits", "source = 'import'"); len(ts) != 2 {
		t.Errorf("%d imported traits, want 2", len(ts))
	}
}
