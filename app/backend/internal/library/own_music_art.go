package library

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// OwnMusicArt resolves image URLs directly from the public music sources.
type OwnMusicArt struct {
	Enabled func() bool
	Artists metadata.ArtistIDSource
	Deezer  *metadata.ArtistImages
}

func (a OwnMusicArt) On() bool {
	return a.Enabled != nil && a.Enabled()
}

// OwnMusicPicture stores the linked Deezer photo or Cover Art Archive image.
func (s *Service) OwnMusicPicture(ctx context.Context, kind, mbid string) (string, error) {
	if !s.OwnArt.On() || s.Artwork == nil || !metadata.ValidMBID(mbid) {
		return "", ErrArtworkURL
	}
	var src string
	switch kind {
	case "artist":
		if s.OwnArt.Artists == nil || s.OwnArt.Deezer == nil {
			return "", ErrArtworkURL
		}
		ids, err := s.OwnArt.Artists.ArtistIDs(ctx, mbid)
		if err != nil {
			return "", err
		}
		if ids.Deezer <= 0 {
			return "", ErrArtworkRejected
		}
		src, err = s.OwnArt.Deezer.ArtistPicture(ctx, ids.Deezer)
		if err != nil {
			return "", err
		}
		if src == "" {
			return "", ErrArtworkRejected
		}
	case "album":
		src = metadata.CoverArtArchive + "/release-group/" + strings.ToLower(mbid) + "/front-500"
	default:
		return "", ErrArtworkURL
	}
	return s.Artwork.Fetch(ctx, src)
}

var archiveCoverServer = regexp.MustCompile(`^(ia[0-9]+\.us|dn[0-9]+\.ca)\.archive\.org$`)

// archiveCoverHost matches the numbered image servers used for cover redirects.
func archiveCoverHost(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && archiveCoverServer.MatchString(u.Host)
}
