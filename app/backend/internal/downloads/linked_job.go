package downloads

import (
	"context"
	"errors"
	"fmt"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// ErrLinkedJob means a Usenet job must stay in its Downloader because a
// Library file is a link to its files.
var ErrLinkedJob = errors.New("this stays in its Downloader with its files")

// linkedJob says why a Usenet job must stay in its Downloader, or "": some
// Downloaders, such as Decypharr, delete the files with the job even when told
// to keep them. It is cantReach when the Downloader could not say where the
// files are. A torrent client keeps files when told, so a torrent may go.
func (m *Manager) linkedJob(ctx context.Context, e Engine, dr domain.Downloader, id string) string {
	if dr.Protocol != "usenet" || id == "" {
		return ""
	}
	return m.sharedKeep(ctx, e, dr, []string{id})[id]
}

// engineToRemove is the engine to remove d from its Downloader with. A job
// that must stay there gives no engine: left then says why, and History too.
func (m *Manager) engineToRemove(ctx context.Context, dr domain.Downloader, d *domain.Download) (e Engine, left string, err error) {
	if e, err = m.engine(ctx, dr); err != nil {
		return nil, "", err
	}
	switch why := m.linkedJob(ctx, e, dr, d.ExternalID); why {
	case "":
		return e, "", nil
	case cantReach(dr):
		return notReached{e}, "", nil
	default:
		left = "Left in " + dr.Name + " with its files: " + why
		m.event(ctx, d, "download_changed", left)
		return nil, left, nil
	}
}

// notReached is the engine of a Downloader that could not say where a job's
// files are: the removal fails, as for any other that does not answer.
type notReached struct{ Engine }

func (notReached) Remove(context.Context, string, bool) error { return errDownloaderUnavailable }

// linkedJobByID is linkedJob as an error, for a Downloader known by its id.
func (m *Manager) linkedJobByID(ctx context.Context, e Engine, downloaderID int64, id string) error {
	var dr domain.Downloader
	if err := database.Get(ctx, m.Store.Read(), "downloaders", downloaderID, &dr); err != nil {
		return err
	}
	switch why := m.linkedJob(ctx, e, dr, id); why {
	case "":
		return nil
	case cantReach(dr):
		return errDownloaderUnavailable
	default:
		return fmt.Errorf("%w: %s", ErrLinkedJob, why)
	}
}
