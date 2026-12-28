package library

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// soundOnly are sound files that are never a music track (importer.IsAudio).
var soundOnly = map[string]bool{".ac3": true, ".eac3": true, ".ec3": true, ".dts": true, ".dtshd": true, ".thd": true, ".truehd": true, ".mp2": true}

// isSoundFile says a file of this name can hold a video's sound.
func isSoundFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return importer.IsAudio(ext) || soundOnly[ext]
}

// soundNamedFor says name is a sound file named like the video called stem
// (its file name without the extension).
func soundNamedFor(stem, name string) bool {
	rest := strings.TrimSuffix(name, filepath.Ext(name))
	if !isSoundFile(name) || len(rest) < len(stem) || !strings.EqualFold(rest[:len(stem)], stem) {
		return false
	}
	rest = rest[len(stem):]
	return rest == "" || strings.ContainsRune(". -_[(", rune(rest[0]))
}

// soundBeside says a sound file named like the video lies next to it:
// "Movie.mka" or "Movie.ger.ac3" with "Movie.mkv".
func soundBeside(video string) (bool, error) {
	entries, err := os.ReadDir(filepath.Dir(video))
	if err != nil {
		return false, err
	}
	stem := strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	for _, e := range entries {
		if !e.IsDir() && soundNamedFor(stem, e.Name()) {
			return true, nil
		}
	}
	return false, nil
}

// besideSound lists the sound files among ents that move with the video
// called stem. Only plain files count, and one named after another video
// with a longer name ("Up In The Air.mka" next to "Up.mkv") is that video's.
func besideSound(stem string, ents []os.DirEntry) []string {
	var longer, out []string
	for _, e := range ents {
		n := e.Name()
		if s := strings.TrimSuffix(n, filepath.Ext(n)); e.Type().IsRegular() && importer.IsVideo(filepath.Ext(n)) && len(s) > len(stem) && strings.EqualFold(s[:len(stem)], stem) {
			longer = append(longer, s)
		}
	}
	for _, e := range ents {
		n := e.Name()
		if e.Type().IsRegular() && soundNamedFor(stem, n) && !slices.ContainsFunc(longer, func(s string) bool { return soundNamedFor(s, n) }) {
			out = append(out, n)
		}
	}
	return out
}

// noSoundOfItsOwn says a video has no audio track, so its sound can come and
// go without the video changing.
func noSoundOfItsOwn(info map[string]any) bool {
	return info[mediafiles.SoundBeside] == true || mediafiles.NoAudioTrack(info)
}

// withSoundBeside returns the facts of a video in the Library with
// mediafiles.SoundBeside as it is on disk now, and whether that changed them.
// A folder that cannot be read changes nothing.
func withSoundBeside(video string, info map[string]any) (map[string]any, bool) {
	if !noSoundOfItsOwn(info) {
		return info, false
	}
	has, err := soundBeside(video)
	if err != nil || has == (info[mediafiles.SoundBeside] == true) {
		return info, false
	}
	return noteBeside(info, has), true
}

func noteBeside(info map[string]any, has bool) map[string]any {
	info = maps.Clone(info)
	delete(info, mediafiles.SoundBeside)
	if has {
		info[mediafiles.SoundBeside] = true
	}
	return info
}

// noteSoundBeside looks for the sound beside every video stored without any,
// before those are judged. One that cannot be looked at now gets the benefit
// of the doubt until a rescan sees it.
func (s *Service) noteSoundBeside(ctx context.Context, by domain.Actor) error {
	files, err := database.Select[mediafiles.File](ctx, s.Store.Read(), "files", "state = 'present' AND json_valid(media_info) AND json_extract(media_info, '$.audio_tracks') = 0")
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := s.noteSoundBesideFile(ctx, f.ID, by); err != nil && !errors.Is(err, database.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (s *Service) noteSoundBesideFile(ctx context.Context, id int64, by domain.Actor) error {
	unlock, err := s.Store.LockFilesCtx(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	db := s.Store.Read()
	var f mediafiles.File
	var v mediafiles.Version
	var lf mediafiles.LibraryFolder
	if err := database.Get(ctx, db, "files", id, &f); err != nil {
		return err
	}
	if err := database.Get(ctx, db, "versions", f.VersionID, &v); err != nil {
		return err
	}
	if err := database.Get(ctx, db, "library_folders", v.LibraryFolderID, &lf); err != nil {
		return err
	}
	if f.State != "present" || !mediafiles.NoAudioTrack(f.MediaInfo) {
		return nil
	}
	full, fi := libraryFile(lf.Path, f.RelativePath)
	if fi != nil {
		if has, err := soundBeside(full); err == nil && !has {
			return nil
		}
	}
	return s.updateFileInspection(ctx, f.ID, noteBeside(f.MediaInfo, true), by)
}
