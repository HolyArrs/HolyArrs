package main

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins/hooks"
)

// importCheckTrouble remembers the plugins whose last import check failed
// (no answer in time, a bad answer, or the plugin stopped), for the health
// check. A good answer from the plugin clears it.
type importCheckTrouble struct {
	mu  sync.Mutex
	bad map[string]string
}

func (t *importCheckTrouble) set(plugin, why string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.bad == nil {
		t.bad = map[string]string{}
	}
	t.bad[plugin] = why
}

func (t *importCheckTrouble) clear(plugin string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.bad, plugin)
}

// Now is each plugin with a failed check and why.
func (t *importCheckTrouble) Now() map[string]string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]string, len(t.bad))
	for k, v := range t.bad {
		out[k] = v
	}
	return out
}

// wireImportCheck lets plugins with sources.import-check look at a finished
// download before it is imported. Every live plugin is asked; the strictest
// answer wins (reject, then review, then pass). A plugin that is down, too
// slow or answers badly is skipped, so the import goes on, and shows in
// Health until it answers again.
func wireImportCheck(im *importer.Importer, b *hooks.Broker, engine func() *plugins.Engine, trouble *importCheckTrouble) {
	im.Check = func(ctx context.Context, ask importer.CheckAsk) importer.CheckAnswer {
		ids := b.Providers(hooks.ImportCheck)
		slices.Sort(ids)
		out := importer.CheckAnswer{Answer: importer.CheckPass}
		for _, id := range ids {
			a, err := hooks.CheckImport(ctx, b, id, importCheckJob(ask, engine(), id))
			if err != nil {
				trouble.set(id, err.Error())
				continue
			}
			trouble.clear(id)
			if strictness(a.Answer) > strictness(out.Answer) {
				out = importer.CheckAnswer{Answer: a.Answer, Reason: id + ": " + a.Reason}
			}
		}
		return out
	}
}

func strictness(answer string) int {
	switch answer {
	case importer.CheckReject:
		return 2
	case importer.CheckReview:
		return 1
	}
	return 0
}

// importCheckJob is what plugin id is handed: the download, and its files
// only where they sit in a folder the owner gave that plugin.
func importCheckJob(ask importer.CheckAsk, e *plugins.Engine, plugin string) hooks.ImportCheckJob {
	j := hooks.ImportCheckJob{DownloadID: ask.Download.ID, Protocol: ask.Protocol, Kind: ask.Kind, Title: ask.Title}
	if ask.Download.ReleaseID != nil {
		j.ReleaseID = *ask.Download.ReleaseID
	}
	if ask.Kind == "album" {
		j.Artist = ask.Title
	}
	for _, p := range ask.Files {
		if ask.Kind == "album" {
			base := filepath.Base(p)
			j.Tracks = append(j.Tracks, hooks.ImportCheckTrack{Title: strings.TrimSuffix(base, filepath.Ext(base))})
		}
		if e == nil {
			continue
		}
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		if name, rel, ok := e.FolderOf(plugin, real); ok {
			j.Files = append(j.Files, hooks.ImportCheckFile{Folder: name, Path: rel})
		}
	}
	return j
}
