package health

import (
	"context"
	"os"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const defaultFolderTimeout = 10 * time.Second

type folderProbe struct {
	stat       os.FileInfo
	statErr    error
	otherDrive bool
	free       int64
	disk       string
	timedOut   bool
}

// probeFolders stats and reads metadata for all Library folders concurrently
// under one shared timeout, so a single sleeping disk or hung mount cannot
// block the rest of the health check.
func (e *Engine) probeFolders(ctx context.Context, lfs []mediafiles.LibraryFolder, free func(string) int64) ([]folderProbe, error) {
	if len(lfs) == 0 {
		return nil, nil
	}
	timeout := e.FolderTimeout
	if timeout <= 0 {
		timeout = defaultFolderTimeout
	}
	statFn := e.statFolder
	if statFn == nil {
		statFn = os.Stat
	}
	chs := make([]chan folderProbe, len(lfs))
	for i, lf := range lfs {
		ch := make(chan folderProbe, 1)
		chs[i] = ch
		go func(lf mediafiles.LibraryFolder, ch chan<- folderProbe) {
			var p folderProbe
			p.stat, p.statErr = statFn(lf.Path)
			if p.statErr == nil && p.stat.IsDir() && !lf.LookOnly {
				p.otherDrive = e.otherDrive(ctx, lf)
				p.free = free(lf.Path)
				p.disk = importer.DiskID(lf.Path)
			}
			ch <- p
		}(lf, ch)
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	expired := false
	out := make([]folderProbe, len(lfs))
	for i, ch := range chs {
		if expired {
			select {
			case p := <-ch:
				out[i] = p
			default:
				out[i] = folderProbe{timedOut: true}
			}
			continue
		}
		select {
		case p := <-ch:
			out[i] = p
		case <-timer.C:
			expired = true
			out[i] = folderProbe{timedOut: true}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return out, nil
}
