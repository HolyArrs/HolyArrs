package main

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// The leftover tools through the app's real routes: an AI app finds a
// show's leftover file, and after the person approves it fills the episode.
func TestMCPMatchesALeftoverFile(t *testing.T) {
	t.Parallel()
	f := newAIFix(t)
	f.turnOn(true)
	ctx := context.Background()
	var show, file int64
	if err := f.s.Write(ctx, func(tx *sql.Tx) error {
		var rules int64
		if err := tx.QueryRow("SELECT id FROM pick_rules LIMIT 1").Scan(&rules); err != nil {
			return err
		}
		folder := &mediafiles.LibraryFolder{Path: t.TempDir(), Kind: "show", Label: "Shows", Health: "ok", SameDiskAs: []int64{}}
		if _, err := database.Insert(tx, "library_folders", folder, domain.System); err != nil {
			return err
		}
		order := "aired"
		title := &mediafiles.Title{Kind: "show", GateDriver: "none", Name: "Copper Valley", SortName: "copper valley", Aliases: []string{}, SourceIDs: map[string]string{},
			MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", EpisodeOrder: &order, MusicTypes: []string{}, WhyAdded: "by_hand",
			Artwork: []string{}, Status: "running", State: "active", KeepUpToDate: true}
		if _, err := database.Insert(tx, "titles", title, domain.System); err != nil {
			return err
		}
		show = title.ID
		version := &mediafiles.Version{TitleID: show, Label: "Main", PickRulesID: rules, LibraryFolderID: folder.ID, FolderName: "Copper Valley", IsMain: true, KeepUpToDate: true}
		if _, err := database.Insert(tx, "versions", version, domain.System); err != nil {
			return err
		}
		season, number, name := 0, 2, "The Runaway Mine"
		special := &mediafiles.Item{TitleID: show, Kind: "episode", Numbers: mediafiles.Numbers{Season: &season, Episode: &number}, Name: &name, KeepUpToDate: true, SourceIDs: map[string]string{}}
		if _, err := database.Insert(tx, "items", special, domain.System); err != nil {
			return err
		}
		if _, err := database.Insert(tx, "slots", &mediafiles.Slot{ItemID: special.ID, VersionID: version.ID, State: mediafiles.SlotWanted}, domain.System); err != nil {
			return err
		}
		reason := "no_episode_numbers"
		left := &mediafiles.File{SlotIDs: []int64{}, VersionID: version.ID, RelativePath: "Copper Valley/the one with the mine.mkv", Size: 12, AddedAt: time.Now(),
			MediaInfo: map[string]any{}, Languages: []string{}, Origin: "found", PlacedBy: "none", Role: "main", State: "present", LeftoverReason: &reason}
		var err error
		file, err = database.Insert(tx, "files", left, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	m, text := f.tool(f.ownKey, "list_leftovers", fmt.Sprintf(`{"show_id":%d}`, show))
	items, _ := m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["file_id"] != float64(file) {
		t.Fatalf("leftovers: %v %q", m, text)
	}
	args := fmt.Sprintf(`"show_id":%d,"matches":[{"file_id":%d,"episodes":["S00E02"]}]`, show, file)
	m, text = f.tool(f.ownKey, "match_leftovers", "{"+args+"}")
	tok, _ := m["confirm_token"].(string)
	if tok == "" {
		t.Fatalf("first call: %v %q", m, text)
	}
	f.approve(f.own, f.csrf, tok)
	if m, text = f.tool(f.ownKey, "match_leftovers", "{"+args+`,"confirm_token":"`+tok+`"}`); m["done"] != true {
		t.Fatalf("approved call: %v %q", m, text)
	}
	var filled int64
	if err := f.s.Read().QueryRowContext(ctx, "SELECT s.file_id FROM slots s JOIN items i ON i.id = s.item_id WHERE i.title_id = ?", show).Scan(&filled); err != nil || filled != file {
		t.Fatalf("S00E02 holds file %d, want %d (%v)", filled, file, err)
	}
	if m, text = f.tool(f.ownKey, "list_leftovers", fmt.Sprintf(`{"show_id":%d}`, show)); m["total"] != 0.0 {
		t.Fatalf("still listed: %v %q", m, text)
	}
	// The member may not manage the Library.
	if _, text = f.tool(f.memKey, "list_leftovers", fmt.Sprintf(`{"show_id":%d}`, show)); text == "" {
		t.Fatal("a member listed leftover files")
	}
}
