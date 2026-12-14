package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// ErrAllImported means every Slot of a finished download was already placed
// by an earlier import, one per episode that finished while the rest of the
// torrent was still coming. There is nothing left to place.
var ErrAllImported = errors.New("every episode of the download is already in the Library")

// SettingPackEpisodes (group "links") turns on placing a multi-episode
// torrent's episodes one by one as each file completes. On unless "false".
const SettingPackEpisodes = "pack_episodes"

// earlyPack reports a download of several episodes that qBittorrent is still
// fetching: its finished episode files may be placed one by one (a season
// pack fetched a few episodes at a time has its own cycle, see packReady).
// The Downloads poll records each file's progress while it runs. A stalled
// download counts too; its Slots are stalled, so nothing is placed until it
// moves again.
func earlyPack(ctx context.Context, q database.Querier, d domain.Download, dr domain.Downloader) bool {
	return (d.State == "downloading" || d.State == "stalled") && dr.Adapter == "qbittorrent" && dr.Protocol == "torrent" &&
		d.PackFiles == nil && len(d.SlotIDs) > 1 && database.SettingOr(ctx, q, "links", SettingPackEpisodes, "") != "false"
}

// checkOn says whether a plugin would look at a download before it is placed.
func (im *Importer) checkOn() bool {
	return im.Check != nil && (im.CheckOn == nil || im.CheckOn())
}

// onDisk keeps the finished files of an unfinished torrent that are where the
// import reads them. qBittorrent can keep an unfinished torrent in a folder
// for incomplete torrents and move it to its save folder only at the end;
// until then its episodes wait for the whole torrent. A name the import
// refuses anyway stays, so the import still says why.
func onDisk(root string, files []domain.SeenFile) []domain.SeenFile {
	var out []domain.SeenFile
	for _, f := range files {
		name := filepath.FromSlash(strings.ReplaceAll(f.Name, `\`, "/"))
		if name == "" || filepath.IsAbs(name) || slices.Contains(strings.Split(filepath.ToSlash(name), "/"), "..") {
			out = append(out, f)
			continue
		}
		if fi, err := os.Stat(inSameNamedFolder(filepath.Join(root, name))); err == nil && fi.Mode().IsRegular() {
			out = append(out, f)
		}
	}
	return out
}

// earlyReady keeps the files of an unfinished multi-episode torrent that are
// complete and not skipped.
func earlyReady(d domain.Download) []domain.SeenFile {
	var files []domain.SeenFile
	for _, f := range d.FilesSeen {
		if f.Priority != 0 && f.Progress >= 1 {
			files = append(files, f)
		}
	}
	return files
}

// seenCands lists every file the client reports, finished or not: the size a
// Release is measured by when only some of its files are here.
func seenCands(d domain.Download) []Candidate {
	all := make([]Candidate, 0, len(d.FilesSeen))
	for _, f := range d.FilesSeen {
		all = append(all, Candidate{Path: f.Name, Size: f.Size})
	}
	return all
}

// noneLive is the answer of an import that finds no Slot waiting for the
// download. Placed already, with the rest of the torrent still coming, it
// waits; with every Slot placed by imports that ran while the torrent was
// still coming, it runs the after-import step once and ends; else it is an
// error.
func (im *Importer) noneLive(ctx context.Context, d domain.Download, dr domain.Downloader, early bool) error {
	if early {
		return ErrPackWaiting
	}
	if im.allImportedEarly(ctx, d, dr) {
		if im.OnImported != nil {
			im.OnImported(ctx, d.ID)
		}
		return ErrAllImported
	}
	return fmt.Errorf("no Slot of download %d waits for it; nothing to import", d.ID)
}

// allImportedEarly says a multi-file qBittorrent download has no Slot left to
// fill: each holds a file, none waits for this download, and an import placed
// something before the download finished.
func (im *Importer) allImportedEarly(ctx context.Context, d domain.Download, dr domain.Downloader) bool {
	if dr.Adapter != "qbittorrent" || d.PackFiles != nil || len(d.SlotIDs) < 2 {
		return false
	}
	for _, id := range d.SlotIDs {
		var sl mediafiles.Slot
		if mediafiles.LoadSlot(ctx, im.Store.Read(), id, &sl) != nil || sl.FileID == nil || sl.State == mediafiles.SlotDownloading || sl.State == mediafiles.SlotImporting {
			return false
		}
		if sl.ActiveDownloadID != nil && *sl.ActiveDownloadID == d.ID {
			return false
		}
	}
	early, _ := importedEarly(ctx, im.Store.Read(), d)
	return early
}

// importedEarly says an import placed part of the download while it was
// still downloading (early), and whether one placed some of it after it
// finished (late).
func importedEarly(ctx context.Context, db *sql.DB, d domain.Download) (early, late bool) {
	if d.FinishedAt == nil {
		return false, false
	}
	early, late, err := mediafiles.PlacedAround(ctx, db, d.ID, *d.FinishedAt)
	return early && err == nil, late && err == nil
}

// earlyLeftDownloads lists the finished downloads that imports placed part
// of only while they were still downloading and that still have a Slot
// waiting, with no import job queued or running. The import asked for when the
// download finished is dropped while an early import still runs, and that
// import may have read the download before it finished.
func earlyLeftDownloads(ctx context.Context, db *sql.DB) ([]int64, error) {
	ids, err := earlyLeftCandidates(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, id := range ids {
		var d domain.Download
		if database.Get(ctx, db, "downloads", id, &d) != nil || d.PackFiles != nil {
			continue
		}
		if early, late := importedEarly(ctx, db, d); early && !late {
			out = append(out, id)
		}
	}
	return out, nil
}

// earlySlots sets aside the Slots of a torrent still downloading that got no
// step yet: their episode file is not complete (or not listed), so they stay
// downloading and no import is held against them. A Slot a file was refused
// for keeps its answer. It reports whether anything is left to place or answer.
func (im *Importer) earlySlots(slots map[int64]*showSlot, ids []int64, root string, plan []mediafiles.PlanStep) bool {
	work := false
	for _, id := range ids {
		ss := slots[id]
		if ss == nil || !ss.live {
			continue
		}
		if ss.step < 0 && ss.lie == "" {
			if _, refused := slotRefusedWhy(root, refLabel(ss.it), plan, ss.sl.ID); !refused {
				ss.live = false
				continue
			}
		}
		work = true
	}
	return work
}
