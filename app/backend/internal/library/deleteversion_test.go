package library

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A movie with a second copy, each with a file of its own.
func twoCopyWorld(t *testing.T) (*Service, *database.Store, mediafiles.LibraryFolder, int64, [2]mediafiles.Version, [2]mediafiles.File) {
	t.Helper()
	svc, s, lf, id := renameWorld(t)
	ctx := context.Background()
	first := putFile(t, s, lf, id, "Dune/Dune 1080p.mkv", "Dune.1080p-X", "imported")
	if _, err := AddVersion(ctx, s, id, VersionInput{Label: "4K", LibraryFolderID: lf.ID}, nil, now, domain.System); err != nil {
		t.Fatal(err)
	}
	vs := versionsOf(t, s, id)
	rel := "Dune [4K]/Dune 2160p.mkv"
	writeFile(t, lf.Path+"/"+rel, "video")
	var slot int64
	for _, sl := range slotsOf(t, s, id) {
		if sl.VersionID == vs[1].ID {
			slot = sl.ID
		}
	}
	second := mediafiles.File{SlotIDs: []int64{slot}, VersionID: vs[1].ID, RelativePath: rel, Size: 10, AddedAt: now, Languages: []string{},
		MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if second.ID, err = database.Insert(tx, "files", &second, domain.System); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE slots SET state = 'in_library', file_id = ? WHERE id = ?", second.ID, slot)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return svc, s, lf, id, [2]mediafiles.Version{vs[0], vs[1]}, [2]mediafiles.File{first, second}
}

func TestStopVersionKeepsFiles(t *testing.T) {
	svc, s, lf, id, vs, fs := twoCopyWorld(t)
	p, err := svc.StopVersion(context.Background(), id, vs[1].ID, RemoveChoice{}, true, domain.System)
	if err != nil || !p.Applied || len(p.Held) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	after := versionsOf(t, s, id)
	if after[1].KeepUpToDate || !after[0].KeepUpToDate || !onDisk(lf, fs[1].RelativePath) {
		t.Fatalf("versions %+v", after)
	}
}

func TestStopVersionDeletesOnlyItsFilesAndUndoes(t *testing.T) {
	svc, s, lf, id, vs, fs := twoCopyWorld(t)
	ctx := context.Background()
	choice := RemoveChoice{DeleteFiles: true}
	p, err := svc.StopVersion(ctx, id, vs[1].ID, choice, false, domain.System)
	if err != nil || len(p.Held) != 1 || p.Held[0].FileID != fs[1].ID || !onDisk(lf, fs[1].RelativePath) || !versionsOf(t, s, id)[1].KeepUpToDate {
		t.Fatalf("plan must change nothing: %+v %v", p, err)
	}
	if p, err = svc.StopVersion(ctx, id, vs[1].ID, choice, true, domain.System); err != nil || !p.Applied {
		t.Fatalf("%+v %v", p, err)
	}
	if onDisk(lf, fs[1].RelativePath) || !onDisk(lf, fs[0].RelativePath) {
		t.Fatal("only the 4K file should leave")
	}
	if len(versionsOf(t, s, id)) != 2 {
		t.Fatal("the Version stays, so the file can come back to it")
	}
	res, _, err := svc.RestoreHeld(ctx, []int64{fs[1].ID}, "", domain.System)
	if err != nil || len(res) != 1 || res[0].Result != "restored" || !onDisk(lf, fs[1].RelativePath) {
		t.Fatalf("restore %+v %v", res, err)
	}
	for _, sl := range slotsOf(t, s, id) {
		if sl.VersionID == vs[1].ID && (sl.FileID == nil || *sl.FileID != fs[1].ID) {
			t.Fatalf("slot %+v", sl)
		}
	}
}

func TestStopVersionRefusals(t *testing.T) {
	svc, s, lf, id, vs, fs := twoCopyWorld(t)
	ctx := context.Background()
	choice := RemoveChoice{DeleteFiles: true}
	if _, err := svc.StopVersion(ctx, id, 999, choice, true, domain.System); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("unknown Version: %v", err)
	}
	runSQL(t, s, "UPDATE slots SET state = 'downloading' WHERE version_id = ?", vs[1].ID)
	if _, err := svc.StopVersion(ctx, id, vs[1].ID, choice, true, domain.System); !errors.Is(err, ErrVersionBusy) {
		t.Fatalf("busy: %v", err)
	}
	runSQL(t, s, "UPDATE slots SET state = 'in_library' WHERE version_id = ?", vs[1].ID)
	runSQL(t, s, "UPDATE files SET protected = 1 WHERE id = ?", fs[1].ID)
	if _, err := svc.StopVersion(ctx, id, vs[1].ID, choice, true, domain.System); !errors.Is(err, ErrProtectedCopy) {
		t.Fatalf("protected: %v", err)
	}
	if !onDisk(lf, fs[1].RelativePath) || !versionsOf(t, s, id)[1].KeepUpToDate {
		t.Fatal("a refusal changed something")
	}
}

// Turning a show's Version off also ends episodes kept on their own in it;
// left-out ones and the other Version's choices stay.
func TestStopShowVersionDropsKeptEpisodes(t *testing.T) {
	for _, how := range []string{"edit", "stop"} {
		w := newShowWorld(t)
		ctx := context.Background()
		sh := w.addShow(t, "Old Show", 1990, "Old Show", 2)
		v, err := AddVersion(ctx, w.s, sh.id, VersionInput{Label: "4K"}, nil, now, domain.System)
		if err != nil {
			t.Fatal(err)
		}
		slots := slotsOf(t, w.s, sh.id)
		var mine []int64
		for _, sl := range slots {
			if sl.VersionID == v.ID {
				mine = append(mine, sl.ID)
			}
		}
		runSQL(t, w.s, "UPDATE slots SET keep_up_to_date = 1")
		runSQL(t, w.s, "UPDATE slots SET keep_up_to_date = 0 WHERE id = ?", mine[1])
		runSQL(t, w.s, "UPDATE versions SET keep_up_to_date = 1 WHERE id = ?", v.ID)
		if how == "edit" {
			off := false
			_, err = EditVersion(ctx, w.s, sh.id, v.ID, VersionChange{KeepUpToDate: &off}, domain.System)
		} else {
			_, err = w.svc.StopVersion(ctx, sh.id, v.ID, RemoveChoice{}, true, domain.System)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, sl := range slotsOf(t, w.s, sh.id) {
			switch {
			case sl.ID == mine[0] && sl.KeepUpToDate != nil,
				sl.ID == mine[1] && (sl.KeepUpToDate == nil || *sl.KeepUpToDate),
				sl.VersionID != v.ID && (sl.KeepUpToDate == nil || !*sl.KeepUpToDate):
				t.Fatalf("%s: slot %+v", how, sl)
			}
		}
	}
}

func TestStopShowVersionDeletesOnlyItsEpisodes(t *testing.T) {
	w := newShowWorld(t)
	ctx := context.Background()
	sh := w.addShow(t, "Old Show", 1990, "Old Show", 2)
	v, err := AddVersion(ctx, w.s, sh.id, VersionInput{Label: "4K"}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	p, err := w.svc.StopVersion(ctx, sh.id, v.ID, RemoveChoice{DeleteFiles: true}, true, domain.System)
	if err != nil || len(p.Held) != 0 {
		t.Fatalf("a Version with no file lists none: %+v %v", p, err)
	}
	p, err = w.svc.StopVersion(ctx, sh.id, sh.version, RemoveChoice{DeleteFiles: true}, true, domain.System)
	if err != nil || len(p.Held) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, f := range sh.files {
		if w.exists(f.RelativePath) {
			t.Fatalf("%s is still there", f.RelativePath)
		}
	}
}
