package main

import (
	"context"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// savedBanner is where the Library's saved banners come from: the metadata
// server's artwork, the one source with banners for movies and shows whose
// pictures the artwork cache may fetch. With own keys the artwork comes
// from fanart.tv, which the cache does not fetch from, so none is saved.
func savedBanner(art func(ctx context.Context, kind, id string) (metadata.ServerArt, error), server string) func(ctx context.Context, kind, tmdbID string) (string, error) {
	return func(ctx context.Context, kind, tmdbID string) (string, error) {
		a, err := art(ctx, kind, tmdbID)
		path, fromServer := strings.CutPrefix(a.Banner, server)
		_, picture := metadata.CutPictureRoot(path)
		if err != nil || !fromServer || !picture {
			return "", err
		}
		return a.Banner, nil
	}
}
