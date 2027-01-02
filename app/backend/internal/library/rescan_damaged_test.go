package library

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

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
