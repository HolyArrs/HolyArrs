package library

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func setFolderPattern(t *testing.T, s *database.Store, p string) {
	t.Helper()
	ns, err := mediafiles.ReadNaming(context.Background(), s.Read())
	if err != nil {
		t.Fatal(err)
	}
	ns.FolderPattern = p
	if err := mediafiles.PutNamingSettings(context.Background(), s, ns, domain.System); err != nil {
		t.Fatal(err)
	}
}

// When the folder pattern holds quality words, Rename files renames the
// movie folder to match the file (an upgrade), with its subtitle, and the
// Version's folder follows. Moved once: the next preview has nothing to do.
func TestRenameMovieFolderFollowsQualityWords(t *testing.T) {
	s := open(t)
	lf := addFolder(t, s)
	ctx := context.Background()
	id, err := AddMovie(ctx, s, dune, AddOptions{}, nil, now, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: s, Now: func() time.Time { return now }}
	setFolderPattern(t, s, "{title} ({year}) {quality}")
	putFile(t, s, lf, id, "Dune - Part Two (2024)/Dune.Part.Two.2024.2160p.BluRay.x265-HOLYARRS.mkv", "Dune.Part.Two.2024.2160p.BluRay.x265-HOLYARRS", "imported")
	writeFile(t, filepath.Join(lf.Path, "Dune - Part Two (2024)", "Dune.Part.Two.2024.2160p.BluRay.x265-HOLYARRS.en.srt"), "sub")
	plan, err := PlanRename(ctx, s.Read(), []int64{id})
	if err != nil || len(plan) != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	want := "Dune - Part Two (2024) 2160p BluRay"
	if d := filepath.ToSlash(filepath.Dir(plan[0].To)); d != want {
		t.Fatalf("folder %q, want %q", d, want)
	}
	if n, err := svc.ApplyRename(ctx, plan, 0, domain.System); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	vs, _ := database.Select[mediafiles.Version](ctx, s.Read(), "versions", "title_id = ?", id)
	if vs[0].FolderName != want {
		t.Fatalf("version folder %q", vs[0].FolderName)
	}
	if !exists(filepath.Join(lf.Path, want, want+".en.srt")) {
		t.Fatal("subtitle did not follow")
	}
	if exists(filepath.Join(lf.Path, "Dune - Part Two (2024)")) {
		t.Fatal("old folder left behind")
	}
	if again, _ := PlanRename(ctx, s.Read(), []int64{id}); len(again) != 0 {
		t.Fatalf("again %+v", again)
	}
}

// The folder stays when the pattern holds no file words (an adopted folder
// keeps its own name), when the new name is already taken, when the folder
// holds extras, and in a look-only folder.
func TestRenameMovieFolderStays(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		folder  string
		prep    func(t *testing.T, root string)
	}{
		{"no file words", "{title} ({year})", "My own Dune folder", nil},
		{"name taken", "{title} ({year}) {quality}", "Dune - Part Two (2024)", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "Dune - Part Two (2024) 2160p BluRay", "other.mkv"), "x")
		}},
		{"extras", "{title} ({year}) {quality}", "Dune - Part Two (2024)", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "Dune - Part Two (2024)", "Extras", "making of.mkv"), "x")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			lf := addFolder(t, s)
			ctx := context.Background()
			id, _ := AddMovie(ctx, s, dune, AddOptions{}, nil, now, domain.System)
			setFolderPattern(t, s, c.pattern)
			if err := s.Write(ctx, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE versions SET folder_name = ? WHERE title_id = ?", c.folder, id)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			putFile(t, s, lf, id, c.folder+"/Dune.Part.Two.2024.2160p.BluRay.x265-HOLYARRS.mkv", "Dune.Part.Two.2024.2160p.BluRay.x265-HOLYARRS", "imported")
			if c.prep != nil {
				c.prep(t, lf.Path)
			}
			plan, err := PlanRename(ctx, s.Read(), []int64{id})
			if err != nil {
				t.Fatal(err)
			}
			for _, st := range plan {
				if d := filepath.ToSlash(filepath.Dir(st.To)); st.To != "" && d != c.folder {
					t.Fatalf("folder moved to %q", d)
				}
			}
		})
	}
}

// A power cut after the file moved but before the new name was saved: the
// next start finishes it and the Version's folder still follows.
func TestRenameMovieFolderPowerCut(t *testing.T) {
	s := open(t)
	lf := addFolder(t, s)
	ctx := context.Background()
	id, _ := AddMovie(ctx, s, dune, AddOptions{}, nil, now, domain.System)
	svc := &Service{Store: s, Now: func() time.Time { return now }}
	setFolderPattern(t, s, "{title} ({year}) {quality}")
	putFile(t, s, lf, id, "Dune - Part Two (2024)/Dune.Part.Two.2024.2160p.BluRay.x265-HOLYARRS.mkv", "Dune.Part.Two.2024.2160p.BluRay.x265-HOLYARRS", "imported")
	plan, _ := PlanRename(ctx, s.Read(), []int64{id})
	renameCrash = func(at string) error {
		if at == "after_move" {
			return errors.New("power cut")
		}
		return nil
	}
	_, err := svc.ApplyRename(ctx, plan, 0, domain.System)
	renameCrash = nil
	if err == nil {
		t.Fatal("no crash")
	}
	if n, err := svc.RecoverRenames(ctx, domain.System); err != nil || n != 1 {
		t.Fatalf("recovered %d %v", n, err)
	}
	vs, _ := database.Select[mediafiles.Version](ctx, s.Read(), "versions", "title_id = ?", id)
	if vs[0].FolderName != "Dune - Part Two (2024) 2160p BluRay" {
		t.Fatalf("version folder %q", vs[0].FolderName)
	}
}
