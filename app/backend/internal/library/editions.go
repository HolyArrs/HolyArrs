package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

var (
	ErrEditionIsAlbum   = errors.New("that edition is already the album's own edition")
	ErrEditionKept      = errors.New("that edition is already kept as its own album")
	ErrEditionPinned    = errors.New("an extra edition always keeps its own edition")
	ErrEditionOfEdition = errors.New("add editions from the album itself, not from an extra edition")
)

// KeepEdition keeps one more edition (a Pressing) of an album as its own
// album row: its own tracks, folder, searching and completion, next to the
// album. The new row follows the album on every refresh and keeps that
// edition.
func (s *Service) KeepEdition(ctx context.Context, partID, pressingID int64, by domain.Actor) (mediafiles.Part, error) {
	var e mediafiles.Part
	var t mediafiles.Title
	err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		var p mediafiles.Part
		if err := database.Get(ctx, tx, "parts", partID, &p); errors.Is(err, database.ErrNotFound) || (err == nil && p.Kind != "album") {
			return ErrNotAlbum
		} else if err != nil {
			return err
		}
		if p.Edition() != "" {
			return ErrEditionOfEdition
		}
		if !p.Included {
			return ErrAlbumNotIncluded
		}
		if err := database.Get(ctx, tx, "titles", p.TitleID, &t); err != nil {
			return err
		}
		ps, err := database.Select[domain.AlbumPressing](ctx, tx, "pressings", "part_id = ? ORDER BY id", p.ID)
		if err != nil {
			return err
		}
		var pr *domain.AlbumPressing
		for i := range ps {
			if ps[i].ID == pressingID {
				pr = &ps[i]
			}
		}
		switch {
		case pr == nil:
			return ErrNoSuchPressing
		case pr.Chosen:
			return ErrEditionIsAlbum
		}
		kept, err := keptEditionsTx(tx, p)
		if err != nil {
			return err
		}
		if kept[pr.MBID] {
			return ErrEditionKept
		}
		// All the artist's albums: their folders sit side by side.
		rows, err := database.Select[mediafiles.Part](ctx, tx, "parts", "title_id = ? AND kind = 'album'", p.TitleID)
		if err != nil {
			return err
		}
		taken := make([]string, len(rows))
		for i := range rows {
			taken[i] = rows[i].Name
		}
		now := s.now()
		e = mediafiles.Part{TitleID: p.TitleID, Kind: "album", Name: editionName(*pr, p.Name, taken), ReleaseType: p.ReleaseType, SecondaryTypes: p.SecondaryTypes,
			ReleaseDate: musicDate(pr.Date), ReleaseDatePrecision: musicDatePrecision(pr.Date), KeepUpToDate: true, Included: true,
			SourceIDs: map[string]string{"musicbrainz": p.SourceIDs["musicbrainz"], "edition": pr.MBID}, Pressings: []mediafiles.Pressing{}}
		if e.ReleaseDate == nil {
			e.ReleaseDate, e.ReleaseDatePrecision = p.ReleaseDate, p.ReleaseDatePrecision
		}
		if e.ID, err = database.Insert(tx, "parts", &e, by); err != nil {
			return err
		}
		// The new row lists the album's editions too, its own one chosen.
		for _, x := range ps {
			x.ID, x.PartID, x.Chosen, x.ChosenBy = 0, e.ID, x.MBID == pr.MBID, "auto"
			if x.Chosen {
				x.ChosenBy = "person"
			}
			if _, err := database.Insert(tx, "pressings", &x, by); err != nil {
				return err
			}
		}
		if _, err := syncTracksTx(ctx, tx, e.TitleID, e, pr.Tracks, now, by); err != nil {
			return err
		}
		_, _, err = trackGatesTx(ctx, tx, e.TitleID, now, by)
		return err
	})
	if err != nil {
		return e, err
	}
	s.Emit(ctx, &domain.Event{Actor: by, Kind: domain.EventAlbumChanged, TitleID: &t.ID, Summary: fmt.Sprintf("%s: %s: edition kept as its own album", t.Name, e.Name),
		Data: map[string]any{"part_id": e.ID, "album_id": partID, "pressing_id": pressingID}, GroupKey: GroupKey(t.ID)})
	s.rematchArtist(ctx, t.ID, by)
	return e, nil
}

// editionName names a kept edition's album row: the edition's own name, or,
// when that is the album's name or another row's, the name with what sets it
// apart ("Harbour Songs (deluxe)", "Harbour Songs (2019 Digital Media)"), so
// that no two rows share a folder. Twins that differ in none of this get the
// start of their MusicBrainz id too. taken holds the names of the other rows.
func editionName(pr domain.AlbumPressing, album string, taken []string) string {
	free := func(name string) bool {
		clean := releasename.CleanName(name)
		return !slices.ContainsFunc(taken, func(t string) bool {
			return strings.EqualFold(strings.TrimSpace(t), strings.TrimSpace(name)) || clean != "" && releasename.CleanName(t) == clean
		})
	}
	if !strings.EqualFold(strings.TrimSpace(pr.Name), strings.TrimSpace(album)) && free(pr.Name) {
		return pr.Name
	}
	tag := pr.Disambiguation
	if tag == "" {
		var bits []string
		if len(pr.Date) >= 4 {
			bits = append(bits, pr.Date[:4])
		}
		if pr.Country != "" {
			bits = append(bits, pr.Country)
		}
		if len(pr.Formats) > 0 {
			bits = append(bits, pr.Formats[0])
		}
		tag = strings.Join(bits, " ")
	}
	if name := pr.Name + " (" + tag + ")"; tag != "" && free(name) {
		return name
	}
	name := pr.Name + " (" + strings.TrimSpace(tag+" "+pr.MBID[:min(8, len(pr.MBID))]) + ")"
	if !free(name) {
		name = pr.Name + " (" + strings.TrimSpace(tag+" "+pr.MBID) + ")"
	}
	return name
}
