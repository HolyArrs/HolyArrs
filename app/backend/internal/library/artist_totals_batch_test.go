package library

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func seedArtistFixture(t testing.TB, s *database.Store, n int, albumsPer, tracksPer int) []int64 {
	t.Helper()
	var ids []int64
	past := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	future := time.Date(2028, 8, 1, 0, 0, 0, 0, time.UTC)
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		lf := mediafiles.LibraryFolder{Kind: "music", Path: t.TempDir(), Health: "ok"}
		if _, err := database.Insert(tx, "library_folders", &lf, domain.System); err != nil {
			return err
		}
		var prID int64
		if err := tx.QueryRow("SELECT id FROM pick_rules LIMIT 1").Scan(&prID); err != nil {
			return err
		}
		for a := range n {
			title := mediafiles.Title{
				Kind: "artist", Name: fmt.Sprintf("Artist %d", a), SortName: fmt.Sprintf("artist %d", a),
				State: "active", Status: "running", MetadataSource: "musicbrainz",
				NewPartsPolicy: "all", ReleaseGate: "released", WhyAdded: "by_hand", GateDriver: "none",
				SourceIDs:    map[string]string{"musicbrainz": fmt.Sprintf("mbid-%d", a)},
				KeepUpToDate: true,
			}
			if _, err := database.Insert(tx, "titles", &title, domain.System); err != nil {
				return err
			}
			ids = append(ids, title.ID)
			// Artist 0 has zero albums.
			if a == 0 && n > 1 && albumsPer <= 3 {
				continue
			}
			// Main version + non-main version (artist 1 tests main_ver ordering).
			vMain := mediafiles.Version{TitleID: title.ID, Label: "Main", IsMain: true, LibraryFolderID: lf.ID, PickRulesID: prID, FolderName: fmt.Sprintf("Artist %d", a)}
			if _, err := database.Insert(tx, "versions", &vMain, domain.System); err != nil {
				return err
			}
			vAlt := mediafiles.Version{TitleID: title.ID, Label: "Alt", IsMain: false, LibraryFolderID: lf.ID, PickRulesID: prID, FolderName: fmt.Sprintf("Artist %d", a)}
			if _, err := database.Insert(tx, "versions", &vAlt, domain.System); err != nil {
				return err
			}
			for al := range albumsPer {
				included := al != 2 // 3rd album excluded
				var dropped *time.Time
				if al == 1 && a == 2 {
					d := past
					dropped = &d
				}
				relDate := past
				if al == 0 && a%2 == 1 {
					relDate = future
				}
				num := al + 1
				part := mediafiles.Part{
					TitleID: title.ID, Kind: "album", Number: &num, Name: fmt.Sprintf("Album %d", al),
					Included: included, DroppedAt: dropped, ReleaseDate: &relDate,
				}
				if _, err := database.Insert(tx, "parts", &part, domain.System); err != nil {
					return err
				}
				for tr := range tracksPer {
					var trDrop *time.Time
					if tr == tracksPer-1 && al == 0 && a == 1 {
						d := past
						trDrop = &d
					}
					trName := fmt.Sprintf("Track %d", tr)
					item := mediafiles.Item{
						TitleID: title.ID, PartID: &part.ID, Kind: "track",
						Name: &trName, KeepUpToDate: tr%3 != 0, DroppedAt: trDrop,
					}
					if _, err := database.Insert(tx, "items", &item, domain.System); err != nil {
						return err
					}
					states := []mediafiles.SlotState{
						mediafiles.SlotInLibrary, mediafiles.SlotBetterWanted, mediafiles.SlotWanted,
						mediafiles.SlotDownloading, mediafiles.SlotFailed, mediafiles.SlotNotOutYet,
					}
					st := states[(a+al+tr)%len(states)]
					var fileID *int64
					if (st == mediafiles.SlotInLibrary || st == mediafiles.SlotBetterWanted) && tr%2 == 0 {
						fState := "present"
						if tr%4 == 0 {
							fState = "missing"
						}
						f := mediafiles.File{
							SlotIDs: []int64{}, VersionID: vMain.ID,
							RelativePath: fmt.Sprintf("a%d/al%d/t%d.flac", a, al, tr),
							Languages:    []string{}, Origin: "imported", PlacedBy: "hardlink",
							Role: "main", State: fState,
						}
						if _, err := database.Insert(tx, "files", &f, domain.System); err != nil {
							return err
						}
						fileID = &f.ID
					}
					slot := mediafiles.Slot{ItemID: item.ID, VersionID: vMain.ID, State: st, FileID: fileID}
					if _, err := database.Insert(tx, "slots", &slot, domain.System); err != nil {
						return err
					}
					// Non-main slot with different state must be ignored.
					altSlot := mediafiles.Slot{ItemID: item.ID, VersionID: vAlt.ID, State: mediafiles.SlotFailed}
					if _, err := database.Insert(tx, "slots", &altSlot, domain.System); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestTotalsBatchMatchesTotals(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	ids := seedArtistFixture(t, s, 6, 3, 6)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	empty, err := TotalsBatch(ctx, s.Read(), nil, now)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty batch: %v %v", empty, err)
	}

	got, err := TotalsBatch(ctx, s.Read(), append(ids, 999999), now)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range append(ids, 999999) {
		want, err := Totals(ctx, s.Read(), id, now)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[id], want) {
			t.Errorf("artist %d:\n  got:  %+v\n  want: %+v", id, got[id], want)
		}
	}
}

func TestTotalsBatchExplainQueryPlan(t *testing.T) {
	s, err := database.Open(t.TempDir(), database.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	plan := func(sqlText string, args ...any) string {
		t.Helper()
		rows, err := s.Read().QueryContext(ctx, "EXPLAIN QUERY PLAN "+sqlText, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var sb strings.Builder
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			sb.WriteString(detail)
			sb.WriteByte('\n')
		}
		return sb.String()
	}

	p1 := plan(mediafiles.ArtistTotalsPartsSQL, "2026-12-30T12:00:00Z", "2026-12-30T12:00:00Z", "[1,2]")
	if !strings.Contains(p1, "parts_title") || strings.Contains(p1, "SCAN parts") {
		t.Fatalf("unexpected ArtistTotalsPartsSQL plan:\n%s", p1)
	}
	p2 := plan(mediafiles.ArtistTotalsTracksSQL, "[1,2]",
		mediafiles.SlotInLibrary, mediafiles.SlotBetterWanted, mediafiles.SlotInLibrary, mediafiles.SlotBetterWanted, mediafiles.SlotBetterWanted, mediafiles.SlotNotOutYet,
		mediafiles.SlotWanted, mediafiles.SlotSearching, mediafiles.SlotHeld, mediafiles.SlotRejected,
		mediafiles.SlotChosen, mediafiles.SlotDownloading, mediafiles.SlotStalled, mediafiles.SlotImporting, mediafiles.SlotFailed, mediafiles.SlotNeedsADecision, "[1,2]")
	for _, want := range []string{"items_title", "sqlite_autoindex_versions_1", "sqlite_autoindex_slots_1"} {
		if !strings.Contains(p2, want) {
			t.Errorf("ArtistTotalsTracksSQL plan missing %q:\n%s", want, p2)
		}
	}
	for _, bad := range []string{"SCAN i ", "SCAN parts", "SCAN slots"} {
		if strings.Contains(p2, bad) {
			t.Errorf("ArtistTotalsTracksSQL plan has full scan %q:\n%s", bad, p2)
		}
	}
}

func BenchmarkTotalsVsBatch(b *testing.B) {
	s, err := database.Open(b.TempDir(), database.Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Close() })
	ids := seedArtistFixture(b, s, 40, 5, 10)
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	b.Run("PerArtist", func(b *testing.B) {
		for range b.N {
			for _, id := range ids {
				if _, err := Totals(ctx, s.Read(), id, now); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("Batched", func(b *testing.B) {
		for range b.N {
			if _, err := TotalsBatch(ctx, s.Read(), ids, now); err != nil {
				b.Fatal(err)
			}
		}
	})
}
