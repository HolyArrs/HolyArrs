package subtitles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/sites"
)

var (
	// ErrPictureFound refuses to turn down a picture subtitle, which can be two files.
	ErrPictureFound = errors.New("a picture subtitle from another app can't be turned down, as it can be two files; remove it by hand")
	// ErrNotSearched refuses to take a subtitle away when no other would be looked for.
	ErrNotSearched = errors.New("HolyArrs would not look for a new one, so the subtitle is left alone: this video doesn't want that language, has another subtitle for it, or no subtitle site is on for it")
)

// turnDownFound moves a subtitle another app left beside the video to the
// holding folder and searches again. There is no site to block, so nothing is
// remembered against it, and the other app may put the same one back.
func (s *Service) turnDownFound(ctx context.Context, row Subtitle, fc *fileCtx, reason string, by domain.Actor) error {
	rel := *row.RelativePath
	full := filepath.Join(fc.lib, filepath.FromSlash(rel))
	if !importer.InsideReal(fc.lib, full) {
		return fmt.Errorf("%s is outside the Library folder", rel)
	}
	if err := s.opensWish(ctx, fc, rel); err != nil {
		return err
	}
	if pictureFile(full) {
		return ErrPictureFound
	}
	to, err := importer.HoldPath(fc.lib, rel, now())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx) // from here on it is finished, even if the caller has gone
	// The row is taken first, so of two calls at once only one moves a file,
	// never the one that came in its place. The move stays out of the write,
	// which can be given up on while a slow disk is still moving.
	if err := s.takeFound(ctx, row); err != nil {
		return err
	}
	// The name may have been taken since, and what is held there is never replaced.
	if err := importer.RenameNoReplace(full, to); err != nil {
		return errors.Join(err, s.giveBackFound(ctx, row, rel)) // it is still there, so its row is too
	}
	titleID, slotID := fc.title.ID, fc.file.SlotIDs[0]
	s.event(ctx, &domain.Event{Actor: by, Kind: EventTurnedDown, TitleID: &titleID, SlotID: &slotID,
		Summary: fmt.Sprintf("Turned down %s, which another app saved", path.Base(rel)),
		Data:    map[string]any{"file_id": row.FileID, "reason": reason, "moved_to": libRel(fc.lib, to)}, GroupKey: "subtitles:" + itoa(row.FileID)})
	if s.Enqueue != nil {
		_ = s.Queue(ctx, row.FileID, nil)
	}
	return nil
}

// opensWish answers nil when a wanted subtitle is missing once the file at rel
// is gone and a site is there to ask, so that a search looks for another.
func (s *Service) opensWish(ctx context.Context, fc *fileCtx, rel string) error {
	wish, err := WishFor(ctx, s.Store.Read(), fc.title.ID, fc.version.ID, fc.item.ID)
	if err != nil {
		return err
	}
	haves, err := s.insideNow(ctx, fc)
	if err != nil {
		return err
	}
	beside, err := besideFiles(fc)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(beside, func(h Have) bool { return h.Path == rel })
	if at < 0 {
		return ErrNotBeside
	}
	wants := judged(fc.video(), fc.file.MediaInfo, wish.Wants).wanted(wish.Wants)
	missing := Missing(wants, append(haves, slices.Delete(slices.Clone(beside), at, at+1)...))
	if len(Missing(missing, beside[at:at+1])) == len(missing) {
		return ErrNotSearched
	}
	// A site that rests comes back by itself; one that is off or waits for an
	// account does not.
	rows, err := database.Select[SiteRow](ctx, s.Store.Read(), "subtitle_sites", "state = 'enabled' OR (state = 'paused' AND paused_until IS NOT NULL)")
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.Kind == "plugin" && !r.MachineMade {
			continue // all it offers is machine-made, and that is not let in
		}
		if k, _ := sites.KindOf(r.Kind); (fc.item.Kind == "movie" && k.Movies) || (fc.item.Kind == "episode" && k.Shows) {
			return nil
		}
	}
	return ErrNotSearched
}

// insideNow returns the subtitles inside the video as the next look will see
// them: the recorded ones while neither the video nor the settings for them
// have changed since the last look, otherwise read anew.
func (s *Service) insideNow(ctx context.Context, fc *fileCtx) ([]Have, error) {
	set := ReadSettings(ctx, s.Store.Read())
	stamp, ok := stampOf(fc.video(), set)
	if was, _, wasOK := storedStamp(ctx, s.Store.Read(), fc.file.ID); ok && wasOK && was == stamp {
		return storedBuiltIn(ctx, s.Store.Read(), fc.file.ID)
	}
	if !set.UseBuiltIn {
		return nil, nil
	}
	inside, _ := builtIn(fc.video(), set.IgnorePictureTracks) // an unreadable video has none worth trusting, as in look
	return inside, nil
}

// pictureFile says whether a subtitle file holds pictures: a VobSub .sub starts
// like the MPEG stream it is, and has an .idx next to it. A .sub that can't be
// read counts as one.
func pictureFile(full string) bool {
	var head [4]byte
	f, err := os.Open(full)
	if err == nil {
		defer f.Close()
		_, err = io.ReadFull(f, head[:])
	}
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return strings.EqualFold(filepath.Ext(full), ".sub")
	}
	return head == [4]byte{0, 0, 1, 0xba}
}
