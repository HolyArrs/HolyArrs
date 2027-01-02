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
)

// A rescan keeps the damaged mark of a file that did not change, and drops it
// once another file is in its place on disk.
func TestRescanDropsTheDamagedMarkOfAReplacedFile(t *testing.T) {
	s, ctx := open(t), context.Background()
	lf := addFolder(t, s)
	folder := "Dune - Part Two (2024)"
	writeInspectionMP4(t, filepath.Join(lf.Path, folder, "Dune.2024.XviD.English.mkv"))
	svc := &Service{Store: s, Metadata: adoptTMDB, Now: func() time.Time { return now }}
	if res, err := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: folder, TMDB: "693134"}}, domain.System); err != nil || res[0].Error != "" {
		t.Fatalf("adopt: %+v %v", res, err)
	}
	// The first read gives the file its stamps.
	if _, err := svc.Rescan(ctx, domain.System); err != nil {
		t.Fatal(err)
	}
	var id, slotID int64
	if err := s.Read().QueryRow("SELECT id, file_id FROM slots WHERE file_id IS NOT NULL").Scan(&slotID, &id); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error { return mediafiles.MarkDamagedTx(ctx, tx, id, now, domain.System) }); err != nil {
		t.Fatal(err)
	}
	for _, replaced := range []bool{false, true} {
		if replaced {
			if err := s.Write(ctx, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE files SET media_info = json_set(media_info, '$.inspection_size', 1, '$.inspection_modified', '0') WHERE id = ?", id)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.Rescan(ctx, domain.System); err != nil {
			t.Fatal(err)
		}
		if got := mediafiles.SlotDamaged(ctx, s.Read(), slotID); got == replaced {
			t.Errorf("replaced %v: damaged %v", replaced, got)
		}
	}
}

// A file put where an import's file was is no longer that import's copy, before
// a rescan saw it and after.
func TestReplacedOnDiskIsNotTheImportsCopy(t *testing.T) {
	s, ctx := open(t), context.Background()
	lf := addFolder(t, s)
	folder := "Dune - Part Two (2024)"
	file := filepath.Join(lf.Path, folder, "Dune.2024.XviD.English.mkv")
	writeInspectionMP4(t, file)
	svc := &Service{Store: s, Metadata: adoptTMDB, Now: func() time.Time { return now }}
	if res, err := svc.Adopt(ctx, lf.ID, []AdoptChoice{{Folder: folder, TMDB: "693134"}}, domain.System); err != nil || res[0].Error != "" {
		t.Fatalf("adopt: %+v %v", res, err)
	}
	rescan := func() {
		t.Helper()
		if _, err := svc.Rescan(ctx, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	rescan() // the first read gives the file its size and time
	var slotID, fileID, titleID, down int64
	if err := s.Read().QueryRow("SELECT s.id, s.file_id, i.title_id FROM slots s JOIN items i ON i.id = s.item_id WHERE s.file_id IS NOT NULL").Scan(&slotID, &fileID, &titleID); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		d := &domain.Downloader{Name: "sab", Adapter: "sabnzbd", Protocol: "usenet", URL: "http://s", AfterImport: "leave", PathMap: []domain.PathMap{}, State: "ok"}
		if _, err := database.Insert(tx, "downloaders", d, domain.System); err != nil {
			return err
		}
		x := &domain.Download{DownloaderID: d.ID, SlotIDs: []int64{slotID}, ExternalID: "x", State: "cleaned", FilesSeen: []domain.SeenFile{}, StartedBy: domain.System}
		var err error
		if down, err = database.Insert(tx, "downloads", x, domain.System); err != nil {
			return err
		}
		imp := &mediafiles.Import{DownloadID: &down, FromPath: "/dl", Kind: "movie", Mode: "auto", State: "done",
			Plan:   []mediafiles.PlanStep{{SourceFile: "/dl/a.mkv", TargetSlotIDs: []int64{slotID}, Method: "hardlink", Why: []string{}}},
			Result: []mediafiles.PlaceResult{{SourceFile: "/dl/a.mkv", Outcome: "placed"}}}
		if _, err := database.Insert(tx, "imports", imp, domain.System); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE files SET created_at = (SELECT created_at FROM imports) WHERE id = ?", fileID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	check := func(when string, want int) {
		t.Helper()
		got, err := mediafiles.CopiesOfDownload(ctx, s.Read(), down, titleID)
		if err != nil || len(got) != want {
			t.Errorf("%s: %d copies, want %d (%v)", when, len(got), want, err)
		}
	}
	check("as imported", 1)
	rescan()
	check("after a rescan that saw no change", 1)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
	check("another file, not rescanned", 0)
	rescan()
	check("another file, rescanned", 0)
	rescan()
	check("another file, rescanned twice", 0)
}

// A plugin that works for hours does not undo what was noted about the file meanwhile.
func TestProcessKeepsTheMarksMadeMeanwhile(t *testing.T) {
	for _, key := range []string{mediafiles.DamagedKey, mediafiles.ReplacedKey} {
		var w *processWorld
		w = newProcessWorld(t, func(ask ProcessAsk) (ProcessMade, error) {
			if err := w.s.Write(context.Background(), func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE files SET media_info = json_set(media_info, '$."+key+"', json('true')) WHERE id = ?", w.file.ID)
				return err
			}); err != nil {
				return ProcessMade{}, err
			}
			return writes("new.mkv", "good")(ask)
		})
		if _, err := w.p.Process(context.Background(), w.file.ID, domain.System); err != nil {
			t.Fatal(err)
		}
		if f := fileRow(t, w.s, w.file.ID); f.MediaInfo["processed_by"] != "remux" || f.MediaInfo[key] != true {
			t.Errorf("%s: %v", key, f.MediaInfo)
		}
	}
}

// An unchanged file whose release name says another resolution than its header
// is judged anew, but it is still the same file: its mark stays.
func TestUnchangedFileOfAnotherResolutionKeepsItsMark(t *testing.T) {
	svc, s, lf, id := renameWorld(t)
	ctx := context.Background()
	f := putFile(t, s, lf, id, "Dune - Part Two (2024)/Dune.mkv", "Dune.Part.Two.2024.1080p.BluRay-GRP", "imported")
	facts := func(size int) map[string]any {
		return map[string]any{"resolution": "720p", "inspection_size": size, "inspection_modified": "5", mediafiles.DamagedKey: true}
	}
	f.MediaInfo = facts(10)
	if err := s.Write(ctx, func(tx *sql.Tx) error { return mediafiles.SetFileFactsTx(ctx, tx, f, now, domain.System) }); err != nil {
		t.Fatal(err)
	}
	if !namesOtherResolution(f, f.MediaInfo) {
		t.Fatal("the name must say another resolution")
	}
	for _, replaced := range []bool{false, true} {
		size := 10
		if replaced {
			size = 11
		}
		if err := svc.updateReplacedFile(ctx, f.ID, facts(size), domain.System); err != nil {
			t.Fatal(err)
		}
		info := fileRow(t, s, f.ID).MediaInfo
		if (info[mediafiles.DamagedKey] == true) == replaced || (info[mediafiles.ReplacedKey] == true) != replaced {
			t.Errorf("replaced %v: %v", replaced, info)
		}
	}
}
