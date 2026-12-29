package discover

import (
	"context"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/shows"
)

// A look at a file on a network share that is away can hang, and Go can't
// call it off. So looks run beside the request, at most maxLooks at once for
// each Library folder and one for each title. A look that hangs keeps its place
// until the share is back; until then its title is not looked at again, and
// once every place hangs nor is the rest of the folder: those requests are
// answered at once.
const maxLooks = 8

// lookStall is how long one file may take. A sleeping disk needs about ten
// seconds to spin up.
var lookStall = 10 * time.Second

var libraryLooks sync.Map // Library folder path -> *folderLooks

type folderLooks struct {
	mu      sync.Mutex
	running map[*look]bool
	away    bool // logged as not answering
}

// look is one request's look at its files, one after the other.
type look struct {
	title string    // the title's folder of the file it is at
	since time.Time // when it came to that file
}

type lookedFile struct {
	id int64
	pf *shows.PluginFile // nil: not there, or in none of the plugin's folders
}

// lookFiles says where a plugin finds files, all of the Library folder root.
// The ones whose disk did not answer in time are missing from the result.
func lookFiles(ctx context.Context, root string, files []mediafiles.File, folderOf FolderOf) []lookedFile {
	v, _ := libraryLooks.LoadOrStore(root, &folderLooks{running: map[*look]bool{}})
	l := v.(*folderLooks)
	me, files := l.enter(ctx, files)
	if me == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	found := make(chan lookedFile, len(files))
	go func() {
		defer close(found)
		defer l.leave(me)
		for _, f := range files {
			if ctx.Err() != nil {
				return
			}
			l.at(me, f)
			r := lookedFile{id: f.ID}
			// An error: gone from disk, or a broken link.
			if real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(f.RelativePath))); err == nil {
				if name, rel, ok := folderOf(real); ok {
					r.pf = &shows.PluginFile{Folder: name, Path: rel}
				}
			}
			found <- r
		}
	}()
	out := make([]lookedFile, 0, len(files))
	late := time.NewTimer(lookStall)
	defer late.Stop()
	for {
		select {
		case r, ok := <-found:
			if !ok {
				l.answers()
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

// enter takes a place for a look at files, without those of a title whose
// look hangs. It is nil when none are left, every place hangs, or ctx ends.
func (l *folderLooks) enter(ctx context.Context, files []mediafiles.File) (*look, []mediafiles.File) {
	for {
		l.mu.Lock()
		hung := map[string]bool{}
		n := 0
		for k := range l.running {
			if time.Since(k.since) >= lookStall {
				hung[k.title] = true
				n++
			}
		}
		var left []mediafiles.File
		for _, f := range files {
			if !hung[titleFolder(f)] {
				left = append(left, f)
			}
		}
		if len(left) == 0 || n >= maxLooks {
			l.mu.Unlock()
			return nil, nil
		}
		if len(l.running) < maxLooks && !l.busy(titleFolder(left[0])) {
			me := &look{title: titleFolder(left[0]), since: time.Now()}
			l.running[me] = true
			l.mu.Unlock()
			return me, left
		}
		l.mu.Unlock()
		select { // the title or every place is taken, and still moves
		case <-ctx.Done():
			return nil, nil
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// busy says whether a look is at title; l.mu is held.
func (l *folderLooks) busy(title string) bool {
	for k := range l.running {
		if k.title == title {
			return true
		}
	}
	return false
}

func (l *folderLooks) at(me *look, f mediafiles.File) {
	l.mu.Lock()
	defer l.mu.Unlock()
	me.title, me.since = titleFolder(f), time.Now()
}

func (l *folderLooks) leave(me *look) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.running, me)
}

func (l *folderLooks) answers() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.away = false
}

func (l *folderLooks) notAnswering(root string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.away {
		l.away = true
		log.Printf("plugins: files in the Library folder %q do not answer; plugins are told their place is unknown", root)
	}
}

func titleFolder(f mediafiles.File) string {
	title, _, _ := strings.Cut(f.RelativePath, "/")
	return title
}
