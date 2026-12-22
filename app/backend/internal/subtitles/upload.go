package subtitles

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"

	"context"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/subtext"
)

// uploadSlack is the room the multipart framing and the language field take
// beyond the subtitle itself.
const uploadSlack = 64 << 10

// maxUploadBody is the largest request body an upload may send.
const maxUploadBody = subtext.MaxText + uploadSlack

// ErrSubtitleExists refuses an upload onto a name that is already taken, by
// a file of any kind.
var ErrSubtitleExists = errors.New("a subtitle file already exists at that name")

// linkInto installs the temporary file at full by hard link, which fails if full exists,
// then drops the temporary name.
// There is no check-then-rename fallback, which could overwrite a file that
// appears in between.
func linkInto(tmp, full string) error {
	if err := os.Link(tmp, full); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrSubtitleExists
		}
		return err
	}
	_ = os.Remove(tmp) // the link is the install; a leftover name is removed by the caller
	return nil
}

// ErrBadUpload refuses an upload that is not one SubRip file with a language.
var ErrBadUpload = errors.New("send one SubRip (.srt) file as file and its language as language")

// UploadPath reports whether p is the upload route of one File. Its handler
// sets its own body limit, larger than the usual API one.
func UploadPath(p string) bool {
	rest, ok := strings.CutPrefix(p, "/api/v1/files/")
	if !ok {
		return false
	}
	id, ok := strings.CutSuffix(rest, "/subtitles/upload")
	if !ok {
		return false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0
}

// checkSRT returns the cleaned text of data when it is plainly a SubRip file.
// Archives, WebVTT, ASS/SSA and anything without a timed SubRip cue are refused.
func checkSRT(data []byte, lang string) (string, error) {
	if len(data) > subtext.MaxText {
		return "", subtext.ErrTooBig
	}
	for _, magic := range []string{"PK\x03\x04", "PK\x05\x06", "Rar!", "7z\xBC\xAF\x27\x1C", "\x1F\x8B"} {
		if bytes.HasPrefix(data, []byte(magic)) {
			return "", fmt.Errorf("%w: archives are not opened here", subtext.ErrNotSubtitle)
		}
	}
	text, err := subtext.CleanFor(data, subtext.SRT, lang)
	if err != nil {
		return "", err
	}
	head := strings.ToLower(strings.TrimSpace(text[:min(len(text), 4096)]))
	if strings.HasPrefix(head, "webvtt") || strings.Contains(head, "[script info]") {
		return "", fmt.Errorf("%w: this is not SubRip", subtext.ErrNotSubtitle)
	}
	if _, err := subtext.ParseCues(text, subtext.SRT); err != nil {
		return "", err
	}
	return text, nil
}

// Upload saves a person's SubRip file beside the video under the name
// <video stem>.<language>.srt. The name comes only from the File's record and
// the chosen language, never from the upload. Nothing at that name is ever
// replaced, a file the app saved included. It returns the saved path relative
// to the Library folder.
func (s *Service) Upload(ctx context.Context, fileID int64, language string, data []byte, by domain.Actor) (string, error) {
	fc, err := s.load(ctx, fileID)
	if err != nil {
		return "", err
	}
	if fc.look {
		return "", mediafiles.ErrLookOnly
	}
	lang := NormLanguage(language)
	if lang == "" {
		return "", fmt.Errorf("%w: unknown language", ErrBadUpload)
	}
	text, err := checkSRT(data, lang)
	if err != nil {
		return "", err
	}
	set := ReadSettings(ctx, s.Store.Read())
	row := Subtitle{FileID: fc.file.ID, Language: lang, Place: "beside", ScoreParts: []Part{}, Origin: "by_hand", State: "present", Sync: map[string]any{}}
	rel := SubtitleName(fc.file.RelativePath, lang, false, false, set.HISuffix, subtext.SRT)
	out, rep := cleanForSave(set, &row, text, subtext.SRT)
	p, err := s.writeHeldMode(ctx, fc, &row, out, rel, nil, by, nil, true)
	if err != nil {
		return p, err
	}
	if rep != nil {
		s.cleaned(ctx, fc, &row, p, holdOriginal(fc.lib, p, text), stepsFor(set, &row), *rep, by)
	}
	// The same event a fetched subtitle sends, so a media server looks again.
	titleID, slotID := fc.title.ID, fc.file.SlotIDs[0]
	s.event(ctx, &domain.Event{Actor: by, Kind: EventSaved, TitleID: &titleID, SlotID: &slotID,
		Summary: fmt.Sprintf("Added a %s subtitle by hand", row.Language),
		Data:    map[string]any{"file_id": fc.file.ID, "language": row.Language, "path": p, "origin": "by_hand"}, GroupKey: "subtitles:" + itoa(fc.file.ID)})
	return p, nil
}

// uploadFields reads the multipart body: exactly one file and one language.
// It never buffers more than the subtitle limit.
func uploadFields(w http.ResponseWriter, r *http.Request) (data []byte, lang string, status int, err error) {
	mt, _, perr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if perr != nil || mt != "multipart/form-data" {
		return nil, "", http.StatusBadRequest, ErrBadUpload
	}
	if r.ContentLength > maxUploadBody {
		return nil, "", http.StatusRequestEntityTooLarge, subtext.ErrTooBig
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	mr, merr := r.MultipartReader()
	if merr != nil {
		return nil, "", http.StatusBadRequest, ErrBadUpload
	}
	var gotFile, gotLang bool
	for {
		part, perr := mr.NextPart()
		if perr == io.EOF {
			break
		}
		if perr != nil {
			return nil, "", bodyStatus(perr), ErrBadUpload
		}
		switch part.FormName() {
		case "file":
			if gotFile {
				return nil, "", http.StatusBadRequest, ErrBadUpload
			}
			gotFile = true
			data, perr = io.ReadAll(io.LimitReader(part, subtext.MaxText+1))
			if perr == nil && len(data) > subtext.MaxText {
				return nil, "", http.StatusRequestEntityTooLarge, subtext.ErrTooBig
			}
		case "language":
			if gotLang {
				return nil, "", http.StatusBadRequest, ErrBadUpload
			}
			gotLang = true
			var b []byte
			b, perr = io.ReadAll(io.LimitReader(part, 65))
			if perr == nil && len(b) > 64 {
				return nil, "", http.StatusBadRequest, fmt.Errorf("%w: unknown language", ErrBadUpload)
			}
			lang = string(b)
		default:
			return nil, "", http.StatusBadRequest, ErrBadUpload
		}
		if perr != nil {
			return nil, "", bodyStatus(perr), ErrBadUpload
		}
	}
	if !gotFile || !gotLang {
		return nil, "", http.StatusBadRequest, ErrBadUpload
	}
	return data, lang, 0, nil
}

func bodyStatus(err error) int {
	var mb *http.MaxBytesError
	if errors.As(err, &mb) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func (a *Handlers) uploadSubtitle(w http.ResponseWriter, r *http.Request) {
	id, ok := subID(r)
	if !ok {
		webserver.Fail(w, http.StatusNotFound, "no such File")
		return
	}
	data, lang, status, err := uploadFields(w, r)
	if err != nil {
		webserver.Fail(w, status, err.Error())
		return
	}
	_, err = a.svc.Upload(r.Context(), id, lang, data, actorOf(r))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrNotFound):
		webserver.Fail(w, http.StatusNotFound, "no such File")
	case errors.Is(err, ErrSubtitleExists), errors.Is(err, ErrNotMain), errors.Is(err, ErrMusic), errors.Is(err, mediafiles.ErrLookOnly):
		webserver.Fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, subtext.ErrTooBig):
		webserver.Fail(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, ErrBadUpload), errors.Is(err, subtext.ErrNotSubtitle):
		webserver.Fail(w, http.StatusBadRequest, err.Error())
	default:
		// Disk errors name full paths, which are not for the response.
		webserver.Internal(w, "subtitles upload", err)
	}
}
