package library

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// musicArtistCandidates uses an exact tagged identity before a name search.
// A tagged lookup returns the full artist so the album list is read once.
func musicArtistCandidates(ctx context.Context, artists metadata.ArtistProvider, root, folder string, readTags bool) ([]metadata.Artist, bool, error) {
	if readTags {
		id, err := musicFolderArtistID(ctx, root, folder)
		if err != nil {
			return nil, false, err
		}
		if id != "" {
			a, err := mbRetry(ctx, func(ctx context.Context) (metadata.Artist, error) { return artists.Artist(ctx, id) })
			if err != nil {
				return nil, false, err
			}
			return []metadata.Artist{a}, true, nil
		}
	}
	found, err := mbRetry(ctx, func(ctx context.Context) ([]metadata.Artist, error) { return artists.SearchArtists(ctx, folder) })
	return found, false, err
}

// Only two regular audio files are sampled. The intersection keeps a shared
// artist when a track also credits a guest, without relying on credit order.
func musicFolderArtistID(ctx context.Context, root, folder string) (string, error) {
	var common map[string]bool
	read := 0
	base := filepath.Join(root, folder)
	err := filepath.WalkDir(base, func(p string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if e.IsDir() {
			rel, _ := filepath.Rel(base, p)
			if p != base && (strings.HasPrefix(e.Name(), ".") || NasSystemDir(e.Name()) || strings.Count(rel, string(filepath.Separator)) >= maxScanDepth) {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || importer.IsAppleDouble(e.Name()) || !importer.IsAudio(filepath.Ext(p)) {
			return nil
		}
		read++
		tg, tagErr := importer.ReadFileTags(p)
		if tagErr == nil && tg.ArtistID != "" {
			ids := map[string]bool{}
			for _, id := range strings.Fields(tg.ArtistID) {
				ids[id] = true
			}
			if common == nil {
				common = ids
			} else {
				for id := range common {
					if !ids[id] {
						delete(common, id)
					}
				}
			}
		}
		if read == 2 {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if common == nil {
		return "", nil
	}
	if len(common) != 1 {
		return "", errors.New("the sampled audio files identify different artists; pick one by hand")
	}
	for id := range common {
		return id, nil
	}
	return "", nil
}
