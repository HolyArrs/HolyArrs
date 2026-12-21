package library

import (
	"context"
	"database/sql"
	"strings"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// adoptedFormat is the format word an adopted file's Release name gets: its
// extension, or for a file that may hold either kind (.m4a, .mka, .mp4)
// the codec read from its headers, so an ALAC library is known as lossless.
func adoptedFormat(abs, ext string) string {
	word := strings.ToUpper(strings.TrimPrefix(ext, "."))
	switch ext {
	case ".m4a", ".mka", ".mp4":
		if info, err := mediafiles.Inspect(abs); err == nil && info.AudioWord() != "" {
			return info.AudioWord()
		}
	}
	return word
}

func flushFoundTracks(ctx context.Context, s *Service, lfID int64, pending []*mediafiles.File, known map[string]bool, by domain.Actor) (int, error) {
	if len(pending) == 0 {
		return 0, nil
	}
	err := s.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, file := range pending {
			if _, err := mediafiles.InsertFoundTx(ctx, tx, lfID, file, by); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, file := range pending {
		known[strings.ToLower(file.RelativePath)] = true
	}
	return len(pending), nil
}
