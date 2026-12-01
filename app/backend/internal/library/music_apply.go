package library

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// unmonitoredKey marks a refresh that includes albums without wanting them.
type unmonitoredKey struct{}

// Unmonitored marks a refresh so the albums it newly includes are not wanted.
func Unmonitored(ctx context.Context) context.Context {
	return context.WithValue(ctx, unmonitoredKey{}, true)
}

// ApplyMusicDefaults gives every artist already in the Library the music
// defaults (new albums, album kinds, extra kinds, Pressing statuses), then
// queues each artist's refresh. Albums an artist already includes keep their
// monitoring and chosen Pressing; with monitor false the albums the new kinds
// bring in are included but not wanted. It answers how many artists changed.
func (s *Service) ApplyMusicDefaults(ctx context.Context, monitor bool, by domain.Actor) (int, error) {
	d, err := ReadMusicDefaults(ctx, s.Store.Read())
	if err != nil {
		return 0, err
	}
	ts, err := database.Select[mediafiles.Title](ctx, s.Store.Read(), "titles", "kind = 'artist' AND state != 'removed' ORDER BY id")
	if err != nil {
		return 0, err
	}
	c := ArtistChoices{NewAlbums: &d.NewAlbums, AlbumTypes: d.AlbumTypes, SecondaryTypes: d.SecondaryTypes, ReleaseStatuses: d.ReleaseStatuses}
	n := 0
	for _, t := range ts {
		if _, _, err := s.setArtistChoices(ctx, t.ID, c, !monitor, by); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// SetArtistChoices changes an artist's new-album choice and album kinds,
// then queues a details refresh so albums now included get their Pressings
// and tracks (and albums no longer included lose theirs).
func (s *Service) SetArtistChoices(ctx context.Context, titleID int64, c ArtistChoices, by domain.Actor) (mediafiles.Title, int64, error) {
	return s.setArtistChoices(ctx, titleID, c, false, by)
}

// setArtistChoices is SetArtistChoices; unmonitored leaves the albums the
// new kinds bring in unmonitored (included, but nothing is wanted yet).
func (s *Service) setArtistChoices(ctx context.Context, titleID int64, c ArtistChoices, unmonitored bool, by domain.Actor) (mediafiles.Title, int64, error) {
	var t mediafiles.Title
	err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		if err := database.Get(ctx, tx, "titles", titleID, &t); err != nil {
			return err
		}
		if t.Kind != "artist" {
			return ErrNotArtist
		}
		var ok bool
		if c.NewAlbums != nil {
			if t.NewPartsPolicy, ok = newAlbumsPolicy(*c.NewAlbums); !ok {
				return ErrBadNewAlbums
			}
		}
		if c.AlbumTypes != nil {
			if t.MusicTypes, ok = cleanList(c.AlbumTypes, MainAlbumKinds); !ok {
				return ErrBadAlbumKinds
			}
		}
		if c.SecondaryTypes != nil {
			if t.MusicSecondary, ok = cleanList(c.SecondaryTypes, ExtraAlbumKinds); !ok {
				return ErrBadExtraKinds
			}
		}
		if c.ReleaseStatuses != nil {
			if t.MusicStatuses, ok = cleanList(c.ReleaseStatuses, PressingStatuses); !ok {
				return ErrBadStatuses
			}
		}
		return database.Update(tx, "titles", &t, by)
	})
	if err != nil {
		return t, 0, err
	}
	s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventArtistChanged, TitleID: &t.ID, Summary: t.Name + ": album choices changed",
		Data: map[string]any{"new_albums": NewAlbumsOf(t.NewPartsPolicy), "album_types": t.MusicTypes, "secondary_types": t.MusicSecondary,
			"release_statuses": t.MusicStatuses}, GroupKey: GroupKey(t.ID)})
	params := map[string]any{"new": true}
	if unmonitored {
		params["unmonitored"] = true
	}
	jobID, _, err := s.Queue.Enqueue(ctx, KindRefreshTitle, &domain.Subject{Type: "title", ID: t.ID}, params,
		fmt.Sprintf("refresh_title:%d", t.ID), by)
	return t, jobID, err
}
