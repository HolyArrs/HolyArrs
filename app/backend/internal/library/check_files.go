package library

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// maxCheckFiles is how many files one check reads, so the answer comes soon on a slow share.
const maxCheckFiles = 10

// CheckedFile is what a check found out about one file.
type CheckedFile struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
	// Result is read, unsupported (a type HolyArrs does not read), failed or missing.
	Result string `json:"result"`
	// Facts are what was read, such as 1080p or flac; Reason is why a read failed.
	Facts  []string `json:"facts"`
	Reason string   `json:"reason,omitempty"`
}

// inspectFile reads a video file's details and stores them when they changed.
// It gives the file's details now (nil when the file cannot be reached) and whether they were stored.
func (s *Service) inspectFile(ctx context.Context, lf mediafiles.LibraryFolder, f mediafiles.File, again bool, by domain.Actor) (map[string]any, bool, error) {
	info, changed := InspectLibraryVideo(lf.Path, f.RelativePath, f.MediaInfo, again)
	replaced := changed && fileReplacedInPlace(f, info) || info != nil && namesOtherResolution(f, info)
	if !changed && !replaced {
		return info, false, nil
	}
	update := s.updateFileInspection
	if replaced {
		update = s.updateReplacedFile
	}
	return info, true, update(ctx, f.ID, info, by)
}

// CheckFiles reads the details of Library files again now, also when they did not change.
func (s *Service) CheckFiles(ctx context.Context, ids []int64, by domain.Actor) ([]CheckedFile, error) {
	unlock := s.Store.LockFiles()
	defer unlock()
	out := []CheckedFile{}
	db := s.Store.Read()
	for _, id := range ids {
		var f mediafiles.File
		var v mediafiles.Version
		var lf mediafiles.LibraryFolder
		var ti mediafiles.Title
		err := database.Get(ctx, db, "files", id, &f)
		if err == nil {
			err = database.Get(ctx, db, "versions", f.VersionID, &v)
		}
		if err == nil {
			err = database.Get(ctx, db, "library_folders", v.LibraryFolderID, &lf)
		}
		if err == nil {
			err = database.Get(ctx, db, "titles", v.TitleID, &ti)
		}
		if errors.Is(err, database.ErrNotFound) {
			continue // gone since it was listed
		}
		if err != nil {
			return out, err
		}
		if f.State != "present" || f.Role != "main" {
			continue
		}
		c := CheckedFile{ID: id, Title: ti.Name, Path: filepath.Join(lf.Path, filepath.FromSlash(f.RelativePath)), Facts: []string{}}
		if _, err := os.Stat(c.Path); errors.Is(err, os.ErrNotExist) {
			c.Result = "missing"
			out = append(out, c)
			continue
		}
		var info map[string]any
		if _, fi := libraryFile(lf.Path, f.RelativePath); fi == nil {
			c.Result, c.Reason = "failed", notInside
			out = append(out, c)
			continue
		}
		if lf.Kind == "music" {
			info, c.Reason, err = s.inspectMusic(ctx, c.Path, f, by)
		} else if info, _, err = s.inspectFile(ctx, lf, f, true, by); err == nil {
			c.Reason = videoReason(info, c.Path)
		}
		if err != nil {
			return out, err
		}
		switch info["inspection_status"] {
		case "complete", "partial":
			c.Result = "read"
			for _, k := range []string{"resolution", "video_codec", "audio_codec", "audio_channels"} {
				if x, _ := info[k].(string); x != "" {
					c.Facts = append(c.Facts, x)
				}
			}
		case "unsupported":
			c.Result = "unsupported"
		default:
			c.Result = "failed"
		}
		if c.Reason != "" {
			c.Result = "failed"
		}
		out = append(out, c)
	}
	return out, nil
}

// inspectMusic reads a music file's codec and channels and stores them, with why a read failed.
func (s *Service) inspectMusic(ctx context.Context, full string, f mediafiles.File, by domain.Actor) (map[string]any, string, error) {
	info := maps.Clone(f.MediaInfo)
	if info == nil {
		info = map[string]any{}
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(full), "."))
	codec, channels, why := "", 0, error(nil)
	if ext == "m4a" || ext == "m4b" || ext == "mp4" {
		var i mediafiles.Info
		if i, why = mediafiles.Inspect(full); why == nil && len(i.AudioCodecs) > 0 {
			codec = i.AudioCodecs[0]
			if len(i.AudioChannels) > 0 {
				channels = i.AudioChannels[0]
			}
		} else if why == nil {
			why = importer.ErrNoAudio
		}
	} else {
		codec, channels, why = importer.AudioFormat(full)
	}
	reason := ""
	switch {
	case why == nil:
		info["inspection_status"], info["container"], info["audio_codec"] = "complete", ext, codec
		delete(info, "audio_channels")
		if w := channelNames[channels]; w != "" {
			info["audio_channels"] = w
		} else {
			reason = "not recognised: audio channels"
		}
		if ext == "m4b" {
			info["container"] = "m4a"
		}
	case errors.Is(why, importer.ErrNoFormat):
		info["inspection_status"] = "unsupported"
	default:
		info["inspection_status"], reason = "error", readReason(why)
	}
	f.MediaInfo = info
	return info, reason, s.Store.Write(ctx, func(tx *sql.Tx) error { return mediafiles.SetFileFactsTx(ctx, tx, f, s.now(), by) })
}

const notInside = "not a regular file inside its library folder"

// videoReason is why a video's details are not all known after a read; "" when they are.
func videoReason(info map[string]any, full string) string {
	if info == nil {
		return notInside
	}
	i, err := mediafiles.Inspect(full)
	if err != nil {
		return readReason(err)
	}
	if i.Status == "unsupported" {
		return ""
	}
	var missing []string
	for _, k := range []string{"video_codec", "resolution", "audio_codec", "audio_channels"} {
		if x, _ := info[k].(string); x == "" {
			missing = append(missing, strings.ReplaceAll(k, "_", " "))
		}
	}
	if missing == nil {
		return ""
	}
	var codecs []string
	for _, t := range i.Tracks {
		if t.Kind != "subtitle" {
			codecs = append(codecs, t.Codec)
		}
	}
	return "not recognised: " + strings.Join(missing, ", ") + " (tracks: " + strings.Join(codecs, ", ") + ")"
}

// channelNames are the channel layouts the Library stats count.
var channelNames = map[int]string{1: "1.0", 2: "2.0", 3: "3.0", 4: "4.0", 5: "5.0", 6: "5.1", 7: "6.1", 8: "7.1"}

// readReason is why a file could not be read, without its path (shown beside it).
func readReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// checkFiles reads the details of the files named now.
func (h *OrganiseHandlers) checkFiles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FileIDs []int64 `json:"file_ids"`
	}
	if !webserver.Decode(w, r, &body, `send {"file_ids": [<id>, ...]}`) {
		return
	}
	if len(body.FileIDs) == 0 || len(body.FileIDs) > maxCheckFiles {
		webserver.Fail(w, http.StatusBadRequest, `send {"file_ids": [<id>, ...]}`)
		return
	}
	res, err := h.Lib.CheckFiles(r.Context(), body.FileIDs, h.actor(r))
	if err != nil {
		webserver.Internal(w, "api", err)
		return
	}
	webserver.WriteJSON(w, http.StatusOK, map[string]any{"files": res})
}
