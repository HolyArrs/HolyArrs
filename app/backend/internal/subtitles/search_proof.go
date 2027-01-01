package subtitles

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/subtitles/subtext"
)

func bytesProof(b []byte) string {
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%d:%s", len(b), hex.EncodeToString(sum[:]))
}

// replacedByOthers returns the rows of another app's subtitles that were
// synced and whose file that app has replaced since. A file that can't be read
// now, such as on a mount that is away, counts as unchanged.
func (s *Service) replacedByOthers(ctx context.Context, fc *fileCtx) (map[int64]bool, error) {
	rows, err := database.Select[Subtitle](ctx, s.Store.Read(), "subtitles", "file_id = ? AND place = 'beside' AND state = 'present' AND origin = 'found'", fc.file.ID)
	out := map[int64]bool{}
	for _, r := range rows {
		proof, ok := r.Sync["written"].(string)
		if !ok || r.RelativePath == nil {
			continue
		}
		f, err := os.Open(filepath.Join(fc.lib, filepath.FromSlash(*r.RelativePath)))
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, subtext.MaxEntryText+1))
		f.Close()
		out[r.ID] = err == nil && bytesProof(b) != proof
	}
	return out, err
}

func fileMatchesProof(name, proof string) bool {
	sizeText, wantHash, ok := strings.Cut(proof, ":")
	if !ok {
		return false
	}
	wantSize, err := strconv.ParseInt(sizeText, 10, 64)
	if err != nil || wantSize < 0 || wantSize > subtext.MaxEntryText {
		return false
	}
	st, err := os.Lstat(name)
	if err != nil || !st.Mode().IsRegular() || st.Size() != wantSize {
		return false
	}
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, wantSize+1))
	return err == nil && n == wantSize && hex.EncodeToString(h.Sum(nil)) == wantHash
}

func savedSubtitleInstalled(lib, target string, note saveNote) (bool, error) {
	if err := validateHeldSubtitles(lib, note.Held); err != nil {
		return false, err
	}
	if !fileMatchesProof(target, note.NewProof) {
		return false, nil
	}
	for _, h := range note.Held {
		_, fromErr := os.Lstat(h.From)
		_, toErr := os.Lstat(h.To)
		if filepath.Clean(h.From) == filepath.Clean(target) {
			if fromErr == nil && toErr == nil {
				continue
			}
			return false, nil
		}
		if errors.Is(fromErr, os.ErrNotExist) && toErr == nil {
			continue
		}
		return false, nil
	}
	return true, nil
}

func validateHeldSubtitles(lib string, held []heldSubtitle) error {
	lib = filepath.Clean(lib)
	holding := filepath.Join(lib, importer.HoldingDir)
	for _, h := range held {
		if !strings.HasPrefix(filepath.Clean(h.From), lib+string(filepath.Separator)) ||
			!strings.HasPrefix(filepath.Clean(h.To), holding+string(filepath.Separator)) ||
			!importer.InsideReal(lib, filepath.Dir(h.From)) || !importer.InsideReal(lib, filepath.Dir(h.To)) {
			return errors.New("a held subtitle path leaves the Library folder")
		}
	}
	return nil
}

func restoreHeldSubtitles(lib string, held []heldSubtitle) error {
	if err := validateHeldSubtitles(lib, held); err != nil {
		return err
	}
	for i := len(held) - 1; i >= 0; i-- {
		h := held[i]
		_, fromErr := os.Lstat(h.From)
		_, toErr := os.Lstat(h.To)
		switch {
		case fromErr == nil && errors.Is(toErr, os.ErrNotExist):
			continue // already put back
		case errors.Is(fromErr, os.ErrNotExist) && errors.Is(toErr, os.ErrNotExist):
			continue // the file vanished before it could be held
		case errors.Is(fromErr, os.ErrNotExist) && toErr == nil:
			if err := os.Rename(h.To, h.From); err != nil {
				return err
			}
		case fromErr == nil && toErr == nil:
			return fmt.Errorf("both the subtitle and its held copy exist at %s", filepath.Base(h.From))
		default:
			return errors.Join(fromErr, toErr)
		}
	}
	return nil
}
