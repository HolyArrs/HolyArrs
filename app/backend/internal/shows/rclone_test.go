package shows

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// A show folder read through rclone (an alias remote of a temp folder) is
// look-only: the scan maps its episodes, adopting brings them in, and
// nothing on the remote changes.
func TestRcloneShowFolder(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "shows")
	showTree(t, src)
	conf := filepath.Join(dir, "rclone.conf")
	if err := os.WriteFile(conf, []byte("[sh]\ntype = alias\nremote = "+src+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := library.UseRcloneConfig(conf); err != nil {
		t.Skip("no rclone program:", err)
	}
	before := snapshot(t, src)

	svc, s, _, _ := addShowService(t)
	ctx := context.Background()
	lf, err := library.AddFolder(ctx, s, library.FolderInput{Path: "remote:sh:", Kind: "show"}, nil, domain.System)
	if err != nil || !lf.LookOnly {
		t.Fatalf("folder %+v %v", lf, err)
	}
	p, err := PlanShowAdoptFrom(ctx, s.Read(), svc.Shows, lf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if lab := byFolder(p)["Lab Show (2025)"]; lab.Status != "matched" || lab.Episodes != 4 {
		t.Fatalf("scan %+v", lab)
	}
	res, err := svc.Adopt(ctx, lf.ID, []library.AdoptChoice{{Folder: "Lab Show (2025)", ID: "tmdb:100"}}, domain.System)
	if err != nil || res[0].Error != "" || res[0].Episodes != 4 {
		t.Fatalf("adopt %+v %v", res, err)
	}
	if !reflect.DeepEqual(snapshot(t, src), before) {
		t.Fatal("files changed on the remote")
	}
}
