package importer

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// sourcesGone reports whether another app took a finished download's files:
// every video or audio file the plan would read is gone while the folder above
// the download is still there. Only a Usenet job (ownFolder) counts: another
// app moves a job's files out and the Downloader keeps the job in its
// history. A torrent counts only once its files were seen here (seenHere):
// before that they may still be on their way.
func sourcesGone(root string, plan []mediafiles.PlanStep, ownFolder bool) bool {
	if !ownFolder || !filepath.IsAbs(root) {
		return false
	}
	if _, err := os.Stat(root); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		if _, err := os.Stat(filepath.Dir(root)); err != nil {
			return false
		}
	}
	// Only video or audio files count, refused ones included, unless the plan
	// has none (archives only): then its archives and side files count.
	anyMedia := slices.ContainsFunc(plan, func(st mediafiles.PlanStep) bool { return IsMedia(filepath.Ext(st.SourceFile)) })
	seen := false
	for _, st := range plan {
		if st.Method == "refuse" && !slices.Contains(st.Why, notInFolderWhy) || !filepath.IsAbs(st.SourceFile) || (anyMedia && !IsMedia(filepath.Ext(st.SourceFile))) {
			continue
		}
		if _, err := os.Lstat(st.SourceFile); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		seen = true
	}
	if !seen {
		_, err := os.Lstat(root)
		return errors.Is(err, fs.ErrNotExist)
	}
	return true
}

// seenHere reports whether an earlier import of download id found every
// video or audio file of plan on this host. A torrent whose files are all gone
// after that was moved or deleted (others link or copy from a seeding torrent,
// which leaves the file), so it is let go like a Usenet job (#744). A file never
// seen here may still be on its way from a seedbox (#819) and keeps waiting.
func seenHere(ctx context.Context, db database.Lister, id int64, plan []mediafiles.PlanStep) bool {
	want := map[string]bool{}
	for _, st := range plan {
		if IsMedia(filepath.Ext(st.SourceFile)) {
			want[st.SourceFile] = true
		}
	}
	if len(want) == 0 {
		return false
	}
	prior, err := database.Select[mediafiles.Import](ctx, db, "imports", "download_id = ? ORDER BY id", id)
	if err != nil {
		return false
	}
	for _, imp := range prior {
		for _, st := range imp.Plan {
			if want[st.SourceFile] && !slices.ContainsFunc(st.Why, func(w string) bool {
				return w == notInFolderWhy || w == NotPresentYetWhy || w == CopyingWhy || w == deadLinkWhy
			}) {
				delete(want, st.SourceFile)
			}
		}
	}
	return len(want) == 0
}

// markGone records every step that was not placed as gone, with the reason.
func markGone(res []mediafiles.PlaceResult) {
	for i := range res {
		if res[i].Outcome != "placed" && res[i].Outcome != "skipped" {
			res[i].Outcome, res[i].Error = "gone", FilesGoneReason
		}
	}
}

// FilesGoneReason is why an import let its download go: every file it would
// read was already removed, as another app sharing the Downloader does after
// its own import.
const FilesGoneReason = "the files were removed by another app before HolyArrs could import them"
