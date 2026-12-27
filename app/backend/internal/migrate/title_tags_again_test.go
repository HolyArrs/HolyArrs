package migrate

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func (l *moveLab) titleTags(t *testing.T) []string {
	t.Helper()
	var cur mediafiles.Title
	if err := database.Get(context.Background(), l.st.Read(), "titles", int64(l.count(t, "SELECT id FROM titles WHERE kind = 'movie'")), &cur); err != nil {
		t.Fatal(err)
	}
	return mediafiles.CleanTags(cur.Tags)
}

// A title an earlier move made takes the tags the plan carries now: ones the
// old app gained after the first import reach it on the next run, tags set
// here stay, and a third run changes nothing. The dry run says so first.
func TestMovedTitleTakesTagsOfALaterRun(t *testing.T) {
	l := newMoveLab(t)
	ctx := context.Background()
	by := domain.Actor{Kind: "user", ID: 1}
	const key = "title:movie:tmdb:603"
	l.move(t, Choices{})
	if got := l.titleTags(t); len(got) != 0 {
		t.Fatalf("first import tags %v", got)
	}

	id := int64(l.count(t, "SELECT id FROM titles WHERE kind = 'movie'"))
	var cur mediafiles.Title
	if err := database.Get(ctx, l.st.Read(), "titles", id, &cur); err != nil {
		t.Fatal(err)
	}
	cur.Tags = []string{"mine"}
	if err := l.st.Write(ctx, func(tx *sql.Tx) error { return database.Update(tx, "titles", &cur, by) }); err != nil {
		t.Fatal(err)
	}

	p := l.plan(t)
	item(t, p, GroupTitles, key).Title.Tags = []string{"kids", "anime"}

	dry := l.mv.Run(ctx, 0, p, true, by, nil)
	if got := lineOf(t, dry, key); got.Result != ResAlready || !strings.Contains(got.Detail, "tags would be added: anime, kids") {
		t.Fatalf("dry run %+v", got)
	}
	if got := l.titleTags(t); !slices.Equal(got, []string{"mine"}) {
		t.Fatalf("the dry run changed tags to %v", got)
	}

	run := func() Line {
		t.Helper()
		var move int64
		if err := l.st.Write(ctx, func(tx *sql.Tx) error {
			res, err := tx.Exec("INSERT INTO moves (created_at, owner_id, state) VALUES ('2026-01-01T00:00:00Z', 1, 'running')")
			if err != nil {
				return err
			}
			move, err = res.LastInsertId()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return lineOf(t, l.mv.run(ctx, move, p, false, by, nil, nil), key)
	}
	if got := run(); got.Result != ResAlready || !strings.Contains(got.Detail, "tags added: anime, kids") {
		t.Fatalf("second move %+v", got)
	}
	if got := l.titleTags(t); !slices.Equal(got, []string{"anime", "kids", "mine"}) {
		t.Fatalf("tags after the second move %v", got)
	}
	if got := run(); strings.Contains(got.Detail, "tags") {
		t.Fatalf("third move not idempotent: %+v", got)
	}
	if got := l.titleTags(t); !slices.Equal(got, []string{"anime", "kids", "mine"}) {
		t.Fatalf("tags after the third move %v", got)
	}
}

// An artist an earlier move made takes later tags the same way.
func TestMovedArtistTakesTagsOfALaterRun(t *testing.T) {
	const mbid = "a0000000-0000-0000-0000-000000000001"
	l := newMoveLab(t)
	ctx := context.Background()
	by := domain.Actor{Kind: "user", ID: 1}
	lf, err := library.AddFolder(ctx, l.st, library.FolderInput{Path: t.TempDir(), Kind: "music", Label: "Music"}, nil, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	answer := mbid
	l.mv.Library.Artists = mergingArtist{mbid: &answer}
	tp := &TitlePlan{Kind: "artist", ID: "mbid:" + mbid, Library: filepath.ToSlash(lf.Path), Folder: "Artist", KeepUpToDate: true}
	p := &Plan{Groups: []Group{{Name: "titles", Items: []Item{{Key: "title:artist:1", Name: "Artist", Title: tp}}}}}
	run := func(dry bool) Line {
		t.Helper()
		var move int64
		if err := l.st.Write(ctx, func(tx *sql.Tx) error {
			res, err := tx.Exec("INSERT INTO moves (created_at, owner_id, state) VALUES ('2026-01-01T00:00:00Z', 1, 'running')")
			if err != nil {
				return err
			}
			move, err = res.LastInsertId()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return l.mv.run(ctx, move, p, dry, by, nil, nil).Lines[0]
	}
	run(false)
	tp.Tags = []string{"flac"}
	if got := run(true); !strings.Contains(got.Detail, "tags would be added: flac") {
		t.Fatalf("dry run %+v", got)
	}
	if got := run(false); got.Result != ResAlready || !strings.Contains(got.Detail, "tags added: flac") {
		t.Fatalf("second move %+v", got)
	}
	var tags string
	if err := l.st.Read().QueryRow("SELECT tags FROM titles WHERE kind = 'artist'").Scan(&tags); err != nil || !strings.Contains(tags, "flac") {
		t.Fatalf("artist tags %q %v", tags, err)
	}
	if got := run(false); strings.Contains(got.Detail, "tags") {
		t.Fatalf("third move not idempotent: %+v", got)
	}
}
