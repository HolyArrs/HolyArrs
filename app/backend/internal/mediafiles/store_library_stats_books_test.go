package mediafiles

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestLibraryStatsBooksCountsAllPartsAndHidesWhenOff(t *testing.T) {
	t.Setenv("HOLYARRS_FLAGS", "books")
	ctx := context.Background()
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	// Add 1 book with an ebook (2048 bytes) and an 80-part audiobook (80 x 1024 = 81920 bytes).
	const epubBytes = int64(2048)
	const partBytes = int64(1024)
	const parts = 80
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		lf := &LibraryFolder{Path: t.TempDir(), Kind: "book", Label: "Books", Health: "ok", SameDiskAs: []int64{}}
		if _, err := database.Insert(tx, "library_folders", lf, domain.System); err != nil {
			return err
		}
		var eRule, aRule int64
		_ = tx.QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"ebook"%' LIMIT 1`).Scan(&eRule)
		_ = tx.QueryRow(`SELECT id FROM pick_rules WHERE kinds LIKE '%"audiobook"%' LIMIT 1`).Scan(&aRule)

		title := &Title{Kind: "book", Name: "The Drowned Observatory", SortName: "The Drowned Observatory", Status: "released", SourceIDs: map[string]string{"holyarrs": "bk-obs"},
			MetadataSource: "holyarrs", KeepUpToDate: true, NewPartsPolicy: "all", ReleaseGate: "released", GateDriver: "none",
			MusicTypes: []string{}, WhyAdded: "by_hand", Artwork: []string{}, State: "active", Tags: []string{}}
		if _, err := database.Insert(tx, "titles", title, domain.System); err != nil {
			return err
		}
		item := &Item{TitleID: title.ID, Kind: "book", KeepUpToDate: true}
		if _, err := database.Insert(tx, "items", item, domain.System); err != nil {
			return err
		}

		ev := &Version{TitleID: title.ID, Label: "Ebook", PickRulesID: eRule, LibraryFolderID: lf.ID, FolderName: "Observatory", KeepUpToDate: true, IsMain: true, AudioLanguages: []string{}, BookFormat: BookEbook}
		if _, err := database.Insert(tx, "versions", ev, domain.System); err != nil {
			return err
		}
		ef := &File{VersionID: ev.ID, RelativePath: "Observatory/The Drowned Observatory.epub", Role: "main", Size: epubBytes, Quality: Quality{Source: "epub"}, State: "present", Origin: "imported", PlacedBy: "copy"}
		if _, err := database.Insert(tx, "files", ef, domain.System); err != nil {
			return err
		}
		if _, err := database.Insert(tx, "slots", &Slot{ItemID: item.ID, VersionID: ev.ID, State: SlotInLibrary, FileID: &ef.ID}, domain.System); err != nil {
			return err
		}

		av := &Version{TitleID: title.ID, Label: "Audiobook", PickRulesID: aRule, LibraryFolderID: lf.ID, FolderName: "Observatory", KeepUpToDate: true, IsMain: false, AudioLanguages: []string{}, BookFormat: BookAudiobook}
		if _, err := database.Insert(tx, "versions", av, domain.System); err != nil {
			return err
		}
		var parentID int64
		for i := 0; i < parts; i++ {
			af := &File{VersionID: av.ID, RelativePath: fmt.Sprintf("Observatory/Part %02d.mp3", i+1), Role: "main", Size: partBytes, Quality: Quality{Source: "mp3"}, State: "present", Origin: "imported", PlacedBy: "copy"}
			if i > 0 {
				p := parentID
				af.ParentFileID = &p
			}
			if _, err := database.Insert(tx, "files", af, domain.System); err != nil {
				return err
			}
			if i == 0 {
				parentID = af.ID
			}
		}
		if _, err := database.Insert(tx, "slots", &Slot{ItemID: item.ID, VersionID: av.ID, State: SlotInLibrary, FileID: &parentID}, domain.System); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	st, err := LibraryStatsOf(ctx, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(st.Kinds, func(k LibraryKindStats) bool { return k.Kind == "books" })
	if idx < 0 {
		t.Fatalf("expected books kind in stats, got %+v", st.Kinds)
	}
	bk := st.Kinds[idx]
	wantBytes := epubBytes + int64(parts)*partBytes
	if bk.Titles != 1 || bk.Files != 1+parts || bk.Bytes != wantBytes {
		t.Fatalf("books stats = titles:%d files:%d bytes:%d, want 1 / %d / %d", bk.Titles, bk.Files, bk.Bytes, 1+parts, wantBytes)
	}
	if _, hasVideo := bk.Facts["video_codec"]; hasVideo {
		t.Fatal("books stats must not include video facts")
	}
	if _, hasAudio := bk.Facts["audio_codec"]; hasAudio {
		t.Fatal("books stats must not include unchecked audio_codec fact")
	}
	if _, hasCh := bk.Facts["audio_channels"]; hasCh {
		t.Fatal("books stats must not include unchecked audio_channels fact")
	}
	containers := bk.Facts["container"]
	if !slices.ContainsFunc(containers, func(b LibraryStatBucket) bool { return b.Value == "epub" && b.Files == 1 && b.Bytes == epubBytes }) {
		t.Fatalf("missing epub bucket in %+v", containers)
	}
	if !slices.ContainsFunc(containers, func(b LibraryStatBucket) bool { return b.Value == "mp3" && b.Files == parts && b.Bytes == int64(parts)*partBytes }) {
		t.Fatalf("missing mp3 bucket in %+v", containers)
	}

	// Switch off: books kind must disappear completely even when shown == nil.
	t.Setenv("HOLYARRS_FLAGS", "")
	off, err := LibraryStatsOf(ctx, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(off.Kinds, func(k LibraryKindStats) bool { return k.Kind == "books" }) {
		t.Fatalf("books must be hidden from stats when switch is off: %+v", off.Kinds)
	}
}
