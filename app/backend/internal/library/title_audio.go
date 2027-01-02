package library

import (
	"fmt"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NewTitleAudio is the audio languages a new title's main copy needs in
// the folder. A title adopted from files already there gets none: its copy
// is what is on disk, and a bulk edit sets languages on such titles.
func NewTitleAudio(lf *mediafiles.LibraryFolder, adopted bool) []string {
	if lf == nil || adopted || len(lf.NewTitleAudio) == 0 {
		return nil
	}
	return slices.Clone(lf.NewTitleAudio)
}

// MainAudio is the audio languages a new title's main copy needs: the ones
// asked for when adding it (an empty list: any audio), else the folder's.
func MainAudio(asked []string, lf *mediafiles.LibraryFolder, adopted bool) []string {
	if asked != nil {
		return asked
	}
	return NewTitleAudio(lf, adopted)
}

// CheckAudioLanguages checks audio languages wanted on a movie or show
// before anything is added (the same rules a Version edit uses).
func CheckAudioLanguages(kind string, audio []string) error {
	_, err := AskedAudio(kind, audio)
	return err
}

// AskedAudio is CheckAudioLanguages that gives the languages as a Version
// stores them. Nil, no choice made, stays nil.
func AskedAudio(kind string, audio []string) ([]string, error) {
	if audio == nil {
		return nil, nil
	}
	_, out, err := copyChoices(kind, "", audio)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCopyChoice, err)
	}
	return out, nil
}
