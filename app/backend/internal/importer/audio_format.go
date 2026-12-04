package importer

import "github.com/HolyArrs/holyarrs/app/backend/internal/importer/tags"

// ErrNoFormat and ErrNoAudio are why AudioFormat could not tell: a type it does not read, or a damaged file.
var (
	ErrNoFormat = tags.ErrNoFormat
	ErrNoAudio  = tags.ErrNoAudio
)

// AudioFormat reads the codec and channel count of a music file from its header.
func AudioFormat(path string) (codec string, channels int, err error) { return tags.Format(path) }
