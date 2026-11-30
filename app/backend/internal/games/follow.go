package games

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strconv"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/downloads"
)

// goneAfter is how long a sent job may be missing from its Downloader
// before it counts as gone: a Downloader still reading a big file shows it
// well within that.
const goneAfter = 15 * time.Minute

// FollowPass reads every unfinished game download from its Downloader,
// places the finished ones in the Games folder and fails the gone ones.
func (s *Service) FollowPass(ctx context.Context) error {
	var dl Sender
	if s.Downloads != nil {
		dl = s.Downloads()
	}
	if dl == nil {
		return nil
	}
	active, err := activeDownloads(ctx, s.Store.Read())
	if err != nil {
		return err
	}
	for _, d := range active {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.followOne(ctx, dl, d)
	}
	return nil
}

func (s *Service) followOne(ctx context.Context, dl Sender, d Download) {
	now := s.now()
	dr, j, err := dl.LooseJob(ctx, d.DownloaderID, d.ExternalID)
	switch {
	case errors.Is(err, downloads.ErrNotFound) && now.Sub(d.SentAt) > goneAfter:
		s.fail(ctx, d, dr.Name+" no longer has it (removed there, or it never arrived).")
		return
	case err != nil:
		// The Downloader did not answer; the next pass asks again.
		return
	}
	// A Usenet job is done only once its Downloader says so (after unpacking);
	// a torrent with every piece is done even when it was stopped there.
	done := j.State == downloads.StateFinished || d.Protocol == "torrent" && j.Progress >= 0.9999 && j.State == downloads.StatePaused
	switch {
	case j.State == downloads.StateFailed:
		why := j.Detail
		if why == "" {
			why = "failed"
		}
		s.fail(ctx, d, dr.Name+" says the download failed: "+why)
		return
	case !done:
		progress := math.Round(j.Progress*1000) / 1000
		if progress != d.Progress || d.State == DLSent {
			_ = s.Store.Write(ctx, func(tx *sql.Tx) error {
				_, err := moveDownload(tx, d.ID, []string{DLSent, DLDownloading}, DLDownloading, progress, "", now)
				return err
			})
		}
		return
	}
	// Finished: one pass places it, and a place cut off by a stop starts again.
	moved := false
	if err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		moved, err = moveDownload(tx, d.ID, []string{DLSent, DLDownloading, DLPlacing}, DLPlacing, 1, "Placing the files.", now)
		return err
	}); err != nil || !moved {
		return
	}
	src, ok := dl.LooseContent(dr, j)
	if !ok {
		why := "HolyArrs cannot see the finished files"
		if src != "" {
			why += " at " + src
		}
		s.stall(ctx, d, why+". Add a path pair to "+dr.Name+" (Settings > Downloaders) so HolyArrs sees its download folder.")
		return
	}
	g, err := getGame(ctx, s.Store.Read(), d.GameID)
	if err != nil {
		return
	}
	st, err := s.readSettings(ctx)
	if err != nil {
		return
	}
	if st.Folder == "" {
		s.stall(ctx, d, "Set the Games folder under Settings > Games so the finished files can be placed.")
		return
	}
	p, _ := PlatformBySlug(g.Platform)
	dest := filepath.Join(st.Folder, safeName(p.Folder), gameFolder(g))
	mode := st.Place
	if d.Protocol == "torrent" && mode == PlaceMove {
		// Moving a torrent's files stops it seeding; a link or copy keeps it.
		mode = PlaceLink
	}
	n, err := place(src, dest, mode)
	if err != nil {
		s.stall(ctx, d, "Placing the files failed: "+err.Error())
		return
	}
	note := fmt.Sprintf("Placed %d files in %s.", n, dest)
	_ = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		if _, err := moveDownload(tx, d.ID, []string{DLPlacing}, DLPlaced, 1, note, s.now()); err != nil {
			return err
		}
		return setGamePlaced(tx, d.GameID, dest, note, s.now())
	})
	log.Printf("games: %s", note)
}

// stall keeps a finished download waiting with the reason, so the next pass
// tries to place it again once the person fixed what was wrong.
func (s *Service) stall(ctx context.Context, d Download, why string) {
	now := s.now()
	_ = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		if _, err := moveDownload(tx, d.ID, []string{DLPlacing}, DLDownloading, 1, why, now); err != nil {
			return err
		}
		return setGameNote(tx, d.GameID, why, now)
	})
}

// fail ends a download and puts its game back to being looked for, with the
// Release turned down so the next search picks another.
func (s *Service) fail(ctx context.Context, d Download, why string) {
	now := s.now()
	_ = s.Store.Write(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		moved, err := moveDownload(tx, d.ID, []string{DLSent, DLDownloading, DLPlacing}, DLFailed, d.Progress, why, now)
		if err != nil || !moved {
			return err
		}
		if err := turnDownByName(tx, d.GameID, d.ReleaseName); err != nil {
			return err
		}
		return setGameState(tx, d.GameID, StateWanted, why, now)
	})
}

// gameFolder is the folder name of one game: "Name (Year)".
func gameFolder(g Game) string {
	name := g.Name
	if g.Year > 0 {
		name += " (" + strconv.Itoa(g.Year) + ")"
	}
	return safeName(name)
}
