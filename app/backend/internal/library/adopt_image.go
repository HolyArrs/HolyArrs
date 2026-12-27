package library

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Disc images. A movie kept as one .iso in its own folder of a look-only
// Library folder is that movie's copy (#2441). HolyArrs never mounts or
// unpacks it. Downloads, imports and writable folders keep to videos.

func discImage(rel string) bool { return strings.EqualFold(path.Ext(rel), ".iso") }

// withLookOnlyImage adds to vids, the videos of v's movie folder, the one
// disc image directly in that folder. Any video that is not an extra wins
// over it, and with several images none is picked.
func withLookOnlyImage(lf mediafiles.LibraryFolder, v mediafiles.Version, vids []AdoptVideo) []AdoptVideo {
	if !lf.LookOnly || v.SharedFolder || v.FolderName == "" {
		return vids
	}
	for _, vid := range vids {
		if !movieExtraIn(v.FolderName, strings.TrimPrefix(vid.Path, v.FolderName+"/")) {
			return vids
		}
	}
	ents, err := os.ReadDir(filepath.Join(lf.Path, filepath.FromSlash(v.FolderName)))
	if err != nil {
		return vids
	}
	var found []AdoptVideo
	for _, e := range ents {
		name := e.Name()
		if !discImage(name) || importer.IsAppleDouble(name) || sampleVideo(name) || movieExtraIn(v.FolderName, name) {
			continue
		}
		p := filepath.Join(lf.Path, filepath.FromSlash(v.FolderName), name)
		fi, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if !fi.Mode().IsRegular() {
			linked, ok := importer.LinkedFile(p)
			if !ok {
				continue
			}
			fi = linked
		}
		if fi.Mode().IsRegular() && fi.Size() > 0 {
			found = append(found, AdoptVideo{Path: path.Join(v.FolderName, name), Size: fi.Size()})
		}
	}
	if len(found) != 1 {
		return vids
	}
	return append(vids, found[0])
}

// videoOverImage drops the disc images from the found files of a movie
// folder when there is a video among them: an image noted earlier and never
// linked must not keep a later video from being the copy.
func videoOverImage(notes []mediafiles.File) []mediafiles.File {
	var videos []mediafiles.File
	for _, f := range notes {
		if !discImage(f.RelativePath) {
			videos = append(videos, f)
		}
	}
	if len(videos) == 0 {
		return notes
	}
	return videos
}

// ownedQuality is the quality of a found or adopted movie file: a disc
// image's source is known from its kind, whatever its name says.
func ownedQuality(rel string, q mediafiles.Quality) mediafiles.Quality {
	if discImage(rel) {
		q.Source = "disc_image"
	}
	return q
}
