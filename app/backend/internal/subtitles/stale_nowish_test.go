package subtitles

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func TestStaleFilesNoWishesParity(t *testing.T) {
	b := subPinSeed(t)
	ctx := context.Background()
	s := &Service{Store: b.f.st}

	// Clear default movie/show wishes and per-title wishes so staleFiles takes staleReplacedSQL.
	wishAll(t, b.f)
	subPinExec(t, b.f.st, `DELETE FROM subtitle_wishes`)

	// Mark 3 looked files as replaced in place (different inspection_size and updated_at >= looked_at).
	for _, fid := range []int64{b.movieFile[0], b.movieFile[5], b.epFile[10]} {
		subPinExec(t, b.f.st, `UPDATE files SET updated_at = '2099-01-01T00:00:00Z',
			media_info = json_set(COALESCE(media_info, '{}'), '$.inspection_size', 999999, '$.inspection_modified', 1700000099)
			WHERE id = ?`, fid)
		subPinExec(t, b.f.st, `INSERT OR REPLACE INTO subtitle_looks (file_id, looked_at, wish, video_size, video_modified)
			VALUES (?, '2026-01-01T00:00:00Z', '[]', 1000, 1700000000)`, fid)
	}

	want := staleReference(t, s, nil)
	got, err := s.staleFiles(ctx, 50, nil, map[int64]bool{})
	if err != nil {
		t.Fatalf("staleFiles: %v", err)
	}
	if len(got) != 3 || !slices.Equal(got, want) {
		t.Fatalf("no-wishes parity mismatch: got %v, want %v", got, want)
	}
}

func BenchmarkStaleFilesNoWishes(b *testing.B) {
	ctx := context.Background()
	st, err := database.Open(filepath.Join(b.TempDir(), "bench.db"), database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		var pr int64
		_ = tx.QueryRow(`SELECT id FROM pick_rules LIMIT 1`).Scan(&pr)
		lf, err := database.Insert(tx, "library_folders", &mediafiles.LibraryFolder{Path: "/movies", Kind: "movie", Label: "Movies", Health: "ok", SameDiskAs: []int64{}}, domain.System)
		if err != nil {
			return err
		}
		for i := range 1000 {
			tid, err := database.Insert(tx, "titles", &mediafiles.Title{
				Kind: "movie", GateDriver: "none", Name: fmt.Sprintf("Film %d", i), SortName: fmt.Sprintf("film %d", i),
				State: "active", Aliases: []string{}, Tags: []string{}, SourceIDs: map[string]string{},
				MetadataSource: "local", NewPartsPolicy: "all", ReleaseGate: "released", MusicTypes: []string{},
				WhyAdded: "by_hand", Artwork: []string{}, Status: "released",
			}, domain.System)
			if err != nil {
				return err
			}
			vid, err := database.Insert(tx, "versions", &mediafiles.Version{TitleID: tid, Label: "Main", PickRulesID: pr, LibraryFolderID: lf, FolderName: fmt.Sprintf("Film %d", i), IsMain: true}, domain.System)
			if err != nil {
				return err
			}
			iid, err := database.Insert(tx, "items", &mediafiles.Item{TitleID: tid, Kind: "movie"}, domain.System)
			if err != nil {
				return err
			}
			fid, err := database.Insert(tx, "files", &mediafiles.File{
				VersionID:    vid,
				RelativePath: fmt.Sprintf("Film %d/film.mkv", i),
				Role:         "main",
				State:        "present",
				Size:         1000,
				Origin:       "imported",
				PlacedBy:     "hardlink",
				MediaInfo:    map[string]any{"audio_languages": []string{"en", "fr"}, "inspection_size": int64(1000), "inspection_modified": int64(1700000000)},
			}, domain.System)
			if err != nil {
				return err
			}
			if _, err := database.Insert(tx, "slots", &mediafiles.Slot{VersionID: vid, ItemID: iid, FileID: &fid, State: mediafiles.SlotInLibrary}, domain.System); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO subtitle_looks (file_id, looked_at, wish, video_size, video_modified) VALUES (?, '2026-01-01T00:00:00Z', '[]', 1000, 1700000000)`, fid); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	s := &Service{Store: st}
	b.Run("staleLookedSQL_full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			rows, err := st.Read().QueryContext(ctx, staleLookedSQL)
			if err != nil {
				b.Fatal(err)
			}
			for rows.Next() {
			}
			rows.Close()
		}
	})
	b.Run("staleReplacedSQL_nowish", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got, err := s.staleFiles(ctx, 50, nil, map[int64]bool{})
			if err != nil || len(got) != 0 {
				b.Fatalf("got %v, err %v", got, err)
			}
		}
	})
}
