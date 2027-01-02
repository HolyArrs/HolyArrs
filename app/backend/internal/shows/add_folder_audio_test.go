package shows

import (
	"context"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// A show added into a folder with audio languages for new titles gets them
// on its main copy.
func TestAddShowTakesFolderAudio(t *testing.T) {
	svc, s, _, _ := addShowService(t)
	ctx := context.Background()
	lf := addShowFolder(t, s)
	it := []string{"it"}
	if _, err := library.UpdateFolder(ctx, s, lf.ID, library.FolderChange{NewTitleAudio: &it}, domain.System); err != nil {
		t.Fatal(err)
	}
	id, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := s.Read().QueryRow("SELECT audio_languages FROM versions WHERE title_id = ? AND is_main = 1", id).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != `["it"]` {
		t.Fatalf("main copy audio %s, want [\"it\"]", got)
	}
}

// Audio languages sent with the add win over the folder's, an empty list asks
// for any audio, and a bad code is refused before anything is added.
func TestAddShowTakesSentAudio(t *testing.T) {
	for _, c := range []struct {
		name string
		sent []string
		want string
	}{{"sent", []string{" ES ", "en", "es"}, `["es","en"]`}, {"any audio", []string{}, "[]"}} {
		t.Run(c.name, func(t *testing.T) {
			svc, s, _, _ := addShowService(t)
			ctx := context.Background()
			lf := addShowFolder(t, s)
			it := []string{"it"}
			if _, err := library.UpdateFolder(ctx, s, lf.ID, library.FolderChange{NewTitleAudio: &it}, domain.System); err != nil {
				t.Fatal(err)
			}
			if _, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{AudioLanguages: []string{"spanish"}}, domain.System); !errors.Is(err, library.ErrCopyChoice) {
				t.Fatalf("bad code: %v", err)
			}
			var n int
			if err := s.Read().QueryRow("SELECT COUNT(*) FROM titles").Scan(&n); err != nil || n != 0 {
				t.Fatalf("%d titles after a refused add, %v", n, err)
			}
			id, _, err := svc.AddShow(ctx, "tmdb:100", ShowAddOptions{AudioLanguages: c.sent}, domain.System)
			if err != nil {
				t.Fatal(err)
			}
			var got string
			if err := s.Read().QueryRow("SELECT audio_languages FROM versions WHERE title_id = ? AND is_main = 1", id).Scan(&got); err != nil || got != c.want {
				t.Fatalf("main copy audio %s, want %s, %v", got, c.want, err)
			}
		})
	}
}
