package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/parts"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Saving artwork and details files beside the media is its own choice in
// its own settings rows, apart from the ID files and the other file rules:
// it stays off until the owner turns it on, on a new install and after an
// update alike, whatever the ID files choice is. Each choice is its own row,
// and a save writes only the choices it names, so an older page or a second
// tab never puts back a choice it did not show.

// localGroup and localPrefix place the saved files choices: their own
// keys in the Where files go group, which the file rules never read.
const (
	localGroup  = "where_files_go"
	localPrefix = "local_files_"
)

// The artwork kinds HolyArrs can save.
const (
	ArtPoster       = "poster"
	ArtFanart       = "fanart"
	ArtBanner       = "banner"
	ArtClearLogo    = "clearlogo"
	ArtSeasonPoster = "season_poster"
	ArtEpisodeThumb = "episode_thumb"
)

// ArtKinds lists every artwork kind, in the order the page shows them.
var ArtKinds = []string{ArtPoster, ArtFanart, ArtBanner, ArtClearLogo, ArtSeasonPoster, ArtEpisodeThumb}

// LocalFolderChoice is what one Library folder saves, in place of the
// general choice.
type LocalFolderChoice struct {
	NFO     bool     `json:"nfo"`
	Artwork []string `json:"artwork"`
}

// LocalFiles are the choices for saving artwork and details files.
type LocalFiles struct {
	// Enabled turns saving on. Off, nothing new is saved or fetched and the
	// files already saved stay.
	Enabled bool `json:"enabled"`
	// NFO saves full details files for movies, shows and episodes.
	NFO bool `json:"nfo"`
	// Artwork lists the artwork kinds saved.
	Artwork []string `json:"artwork"`
	// Language is the language of titles, plots, taglines, genres and
	// artwork with lettering; FallbackLanguage is used for each one missing
	// in it, "" for none.
	Language         string `json:"language"`
	FallbackLanguage string `json:"fallback_language"`
	// Folders are Library folders with their own choice, by folder id.
	Folders map[string]LocalFolderChoice `json:"folders"`
}

// DefaultLocalFiles are the choices before the owner changes any.
func DefaultLocalFiles() LocalFiles {
	return LocalFiles{NFO: true, Artwork: slices.Clone(ArtKinds), Language: "en", FallbackLanguage: "en", Folders: map[string]LocalFolderChoice{}}
}

// For is what a Library folder saves: its details files and the artwork
// kinds it asks for.
func (c LocalFiles) For(folderID int64) (nfo bool, art map[string]bool) {
	nfo, list := c.NFO, c.Artwork
	if f, ok := c.Folders[strconv.FormatInt(folderID, 10)]; ok {
		nfo, list = f.NFO, f.Artwork
	}
	art = map[string]bool{}
	for _, k := range list {
		art[k] = true
	}
	return nfo, art
}

// Languages are the languages to read texts in: the chosen one, then the
// fallback when there is one.
func (c LocalFiles) Languages() []string {
	out := []string{c.Language}
	if c.FallbackLanguage != "" && c.FallbackLanguage != c.Language {
		out = append(out, c.FallbackLanguage)
	}
	return out
}

var (
	ErrLocalArtwork  = errors.New("artwork lists only poster, fanart, banner, clearlogo, season_poster and episode_thumb")
	ErrLocalLanguage = errors.New("language must be a language HolyArrs has texts in, such as en, de or pt-br")
	ErrLocalFallback = errors.New(`fallback_language must be "" (none) or a language HolyArrs has texts in`)
	ErrLocalFolder   = errors.New("folders are keyed by Library folder id, and null puts a folder back on the general choice")
	ErrLocalField    = errors.New(`send any of {"enabled","nfo","artwork","language","fallback_language","folders"}`)
)

func cleanArtwork(list []string) ([]string, error) {
	out := []string{}
	for _, k := range list {
		if !slices.Contains(ArtKinds, k) {
			return nil, ErrLocalArtwork
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return slices.Index(ArtKinds, out[i]) < slices.Index(ArtKinds, out[j]) })
	return out, nil
}

// ReadLocalFiles loads the saved choices over the defaults.
func ReadLocalFiles(ctx context.Context, db database.Lister) (LocalFiles, error) {
	c := DefaultLocalFiles()
	err := database.EachSetting(ctx, db, localGroup, func(k, v string) {
		k, ok := strings.CutPrefix(k, localPrefix)
		if !ok {
			return
		}
		switch {
		case k == "enabled":
			c.Enabled = v == "true"
		case k == "nfo":
			c.NFO = v == "true"
		case k == "artwork":
			var list []string
			if json.Unmarshal([]byte(v), &list) == nil {
				if clean, err := cleanArtwork(list); err == nil {
					c.Artwork = clean
				}
			}
		case k == "language":
			if metadata.IsTextLanguage(v) {
				c.Language = v
			}
		case k == "fallback_language":
			if v == "" || metadata.IsTextLanguage(v) {
				c.FallbackLanguage = v
			}
		case strings.HasPrefix(k, "folder_"):
			var f LocalFolderChoice
			if v == "" || json.Unmarshal([]byte(v), &f) != nil {
				return
			}
			if clean, err := cleanArtwork(f.Artwork); err == nil {
				f.Artwork = clean
				c.Folders[strings.TrimPrefix(k, "folder_")] = f
			}
		}
	})
	return c, err
}

// localChange is one choice row a save writes.
type localChange struct{ key, value string }

// localFolderPatch is one folder's part of a save: clear puts the folder back
// on the general choice; otherwise only the fields sent change, so two pages
// that each change one field of the same folder never undo each other.
type localFolderPatch struct {
	id      string
	clear   bool
	nfo     *bool
	artwork []string
}

// isNull tells JSON null apart, which Unmarshal would quietly read as false
// or "" and so save a value nobody chose.
func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func localBool(raw json.RawMessage, name string) (bool, error) {
	var b bool
	if isNull(raw) || json.Unmarshal(raw, &b) != nil {
		return false, fmt.Errorf("%s must be true or false", name)
	}
	return b, nil
}

func localArtwork(raw json.RawMessage) ([]string, error) {
	var list []string
	if isNull(raw) || json.Unmarshal(raw, &list) != nil || list == nil {
		return nil, ErrLocalArtwork
	}
	return cleanArtwork(list)
}

// parseLocalChanges reads the choices a save names, checked, and leaves the
// rest out. Folder ids are checked by the caller.
func parseLocalChanges(body []byte) ([]localChange, []localFolderPatch, error) {
	var in map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&in); err != nil || in == nil {
		return nil, nil, ErrLocalField
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, nil, ErrLocalField
	}
	var out []localChange
	var folders []localFolderPatch
	for k, raw := range in {
		switch k {
		case "enabled", "nfo":
			b, err := localBool(raw, k)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, localChange{k, strconv.FormatBool(b)})
		case "artwork":
			clean, err := localArtwork(raw)
			if err != nil {
				return nil, nil, err
			}
			b, _ := json.Marshal(clean)
			out = append(out, localChange{k, string(b)})
		case "language":
			var v string
			if isNull(raw) || json.Unmarshal(raw, &v) != nil || !metadata.IsTextLanguage(v) {
				return nil, nil, ErrLocalLanguage
			}
			out = append(out, localChange{k, v})
		case "fallback_language":
			var v string
			if isNull(raw) || json.Unmarshal(raw, &v) != nil || v != "" && !metadata.IsTextLanguage(v) {
				return nil, nil, ErrLocalFallback
			}
			out = append(out, localChange{k, v})
		case "folders":
			var m map[string]json.RawMessage
			if isNull(raw) || json.Unmarshal(raw, &m) != nil {
				return nil, nil, ErrLocalFolder
			}
			for id, fraw := range m {
				if n, err := strconv.ParseInt(id, 10, 64); err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
					return nil, nil, ErrLocalFolder
				}
				p := localFolderPatch{id: id, clear: isNull(fraw)}
				if !p.clear {
					var fields map[string]json.RawMessage
					if json.Unmarshal(fraw, &fields) != nil || fields == nil {
						return nil, nil, ErrLocalFolder
					}
					for fk, fv := range fields {
						switch fk {
						case "nfo":
							b, err := localBool(fv, "nfo")
							if err != nil {
								return nil, nil, err
							}
							p.nfo = &b
						case "artwork":
							clean, err := localArtwork(fv)
							if err != nil {
								return nil, nil, err
							}
							p.artwork = clean
						default:
							return nil, nil, fmt.Errorf("%w: a folder takes nfo and artwork", ErrLocalFolder)
						}
					}
				}
				folders = append(folders, p)
			}
		default:
			return nil, nil, ErrLocalField
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	sort.Slice(folders, func(i, j int) bool { return folders[i].id < folders[j].id })
	return out, folders, nil
}

// SaveLocalChoices writes the choices the body names in one transaction and
// leaves every other choice as saved. A folder's fields merge into what the
// transaction reads, and a folder that had no choice of its own starts from
// the general one. It reports whether saving was turned on by this save.
func (s *Service) SaveLocalChoices(ctx context.Context, body []byte, by domain.Actor) (LocalFiles, bool, error) {
	changes, folders, err := parseLocalChanges(body)
	if err != nil {
		return LocalFiles{}, false, err
	}
	for _, f := range folders {
		id, _ := strconv.ParseInt(f.id, 10, 64)
		var lf mediafiles.LibraryFolder
		if database.Get(ctx, s.Store.Read(), "library_folders", id, &lf) != nil {
			return LocalFiles{}, false, fmt.Errorf("%w: no Library folder %d", ErrLocalFolder, id)
		}
	}
	var before LocalFiles
	err = s.Store.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if before, err = ReadLocalFiles(ctx, tx); err != nil {
			return err
		}
		for _, ch := range changes {
			if err := database.PutSetting(tx, localGroup, localPrefix+ch.key, ch.value, by, s.now()); err != nil {
				return err
			}
		}
		if len(folders) == 0 {
			return nil
		}
		now, err := ReadLocalFiles(ctx, tx)
		if err != nil {
			return err
		}
		for _, f := range folders {
			value := ""
			if !f.clear {
				cur, own := now.Folders[f.id]
				if !own {
					cur = LocalFolderChoice{NFO: now.NFO, Artwork: slices.Clone(now.Artwork)}
				}
				if f.nfo != nil {
					cur.NFO = *f.nfo
				}
				if f.artwork != nil {
					cur.Artwork = f.artwork
				}
				b, _ := json.Marshal(cur)
				value = string(b)
			}
			if err := database.PutSetting(tx, localGroup, localPrefix+"folder_"+f.id, value, by, s.now()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return LocalFiles{}, false, err
	}
	after, err := ReadLocalFiles(ctx, s.Store.Read())
	return after, after.Enabled && !before.Enabled, err
}

// localFilesOn reads the choices and says whether files may be saved now:
// the held-back switch is on, the owner turned saving on, and hands-off
// mode is off. Every step that would fetch or write asks again.
func (s *Service) localFilesOn(ctx context.Context) (LocalFiles, bool) {
	if !startup.FeatureOn(startup.LocalArtworkNFO) {
		return LocalFiles{}, false
	}
	db := s.Store.Read()
	c, err := ReadLocalFiles(ctx, db)
	if err != nil || !c.Enabled || parts.HandsOff(ctx, db) {
		return c, false
	}
	return c, true
}
