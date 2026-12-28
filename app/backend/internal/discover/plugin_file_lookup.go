package discover

import (
	"context"
	"log"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// A look at a file on a network share that is away can hang, and Go can't
// call it off. So the looks run beside the request, at most lookersPerFolder
// at once for each Library folder: a share that is away holds that many at
// most, however often it is asked for. The request stops waiting when it is
// cancelled, or when its folder has not answered for lookStall.
const lookersPerFolder = 8

var (
	lookStall   = 10 * time.Second // a sleeping disk takes about that to spin up
	folderLooks sync.Map // Library folder path -> *folderLook
)

type folderLook struct {
	slots    chan struct{}
	answered atomic.Int64 // when a look in this folder last came back
	away     atomic.Bool  // logged as not answering
}

type lookResult struct {
	id int64
	pf *shows.PluginFile // nil: not there, or in none of the plugin's folders
}

// lookFiles says where plugin finds files, all of the Library folder root.
// Files that can't be looked up in time are left out.
func lookFiles(ctx context.Context, root, plugin string, files []mediafiles.File, folderOf FolderOf) []lookResult {
	v, _ := folderLooks.LoadOrStore(root, &folderLook{slots: make(chan struct{}, lookersPerFolder)})
	l := v.(*folderLook)
	late := time.NewTimer(lookStall)
	defer late.Stop()
	// Wait for a place as long as the folder still answers others.
	for waiting := true; waiting; {
		select {
		case l.slots <- struct{}{}:
			waiting = false
		case <-ctx.Done():
			return nil
		case <-late.C:
			idle := time.Since(time.Unix(0, l.answered.Load()))
			if idle >= lookStall {
				l.notAnswering(root)
				return nil
			}
			late.Reset(lookStall - idle)
		}
	}
	stop, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan lookResult, len(files))
	go func() {
		defer func() { <-l.slots; close(results) }()
		for _, f := range files {
			if stop.Err() != nil {
				return
			}
			r := lookResult{id: f.ID}
			real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(f.RelativePath)))
			if err == nil { // else gone from disk, or a broken link
				if name, rel, ok := folderOf(plugin, real); ok {
					r.pf = &shows.PluginFile{Folder: name, Path: rel}
				}
			}
			l.answered.Store(time.Now().UnixNano())
			l.away.Store(false)
			results <- r
		}
	}()
	out := make([]lookResult, 0, len(files))
	late.Reset(lookStall)
	for {
		select {
		case r, ok := <-results:
			if !ok {
				return out
			}
			out = append(out, r)
			late.Reset(lookStall)
		case <-ctx.Done():
			return out
		case <-late.C:
			l.notAnswering(root)
			return out
		}
	}
}

func (l *folderLook) notAnswering(root string) {
	if !l.away.Swap(true) {
		log.Printf("plugins: the Library folder %q is not answering; its files are left out of plugin answers", root)
	}
}
