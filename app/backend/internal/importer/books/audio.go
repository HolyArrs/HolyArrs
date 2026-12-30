package books

import (
	"errors"
	"io"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/importer/tags"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// slowest is the lowest bitrate a length is believed at. Speech needs several
// times as much, so a file below it has a header that lies.
const slowest = 1000

func readMP3(r io.ReaderAt, size int64) (File, []byte, error) {
	out := File{Type: MP3, Codec: "mp3"}
	cover, err := out.tags(r, size)
	if err != nil {
		return out, nil, err
	}
	audio, err := tags.ReadMP3(r, size)
	switch {
	case errors.Is(err, tags.ErrNoAudio):
		return out, nil, refuse(Damaged, "it holds no mp3 audio")
	case errors.Is(err, tags.ErrCutShort):
		return out, nil, refuse(Damaged, "it ends before its audio does; the download may have stopped early")
	case err != nil:
		return out, nil, err
	}
	out.Channels = audio.Channels
	out.length(audio.LengthMS, size)
	return out, cover, nil
}

func readM4B(r io.ReaderAt, size int64) (File, []byte, error) {
	out := File{Type: M4B}
	if cut := mediafiles.TruncatedReaderAt(r, size); cut != "" {
		return out, nil, refuse(Damaged, "it is cut off or has no index; the download may have stopped early")
	}
	info, err := mediafiles.InspectReaderAt(r, size)
	switch {
	case errors.Is(err, mediafiles.ErrLimit):
		return out, nil, refuse(PastLimit, "it lists more tracks or parts than a book has")
	case errors.Is(err, mediafiles.ErrMalformed):
		return out, nil, refuse(Damaged, "its index is broken")
	case err != nil:
		return out, nil, err
	}
	var audio *mediafiles.Track
	for i, t := range info.Tracks {
		switch {
		case t.Kind == "video" && !t.Picture():
			return out, nil, refuse(Unsupported, "a video")
		case t.Kind == "audio" && audio == nil:
			audio = &info.Tracks[i]
		}
	}
	if audio == nil {
		return out, nil, refuse(Damaged, "it holds no audio track")
	}
	cover, err := out.tags(r, size)
	if err != nil {
		return out, nil, err
	}
	switch audio.Codec {
	case "enca", "drms", "aavd", "aaxc":
		return out, nil, refuse(Locked, "copy protected")
	}
	out.Codec, out.Channels, out.Profile = audio.Format, audio.Channels, audio.Profile
	if audio.Language != "" {
		out.Hints.language(audio.Language, "audio track")
	}
	out.length(int(info.Duration.Milliseconds()), size)
	return out, cover, nil
}

// length sets the length and the real bitrate. A length no real file of that
// size can have is not known.
func (f *File) length(ms int, size int64) {
	if rate := bitrate(size, ms); rate >= slowest {
		f.LengthMS, f.Bitrate = ms, rate
	}
}

// tagMeans says which tag says what. Audiobooks have no standard: these are
// the names the common taggers and stores write.
var tagMeans = map[string]string{}

func init() {
	for means, names := range map[string]string{
		"title":     "TALB TAL ©alb album TIT2 TT2 ©nam title",
		"subtitle":  "TIT3 TT3 ©st3 subtitle",
		"author":    "TPE1 TP1 TPE2 TP2 ©ART aART artist album_artist albumartist author ©aut",
		"narrator":  "TCOM TCM ©wrt ©nrt composer narrator narratedby narrated_by",
		"series":    "MVNM ©mvn mvnm movementname series GRP1 TIT1 TT1 ©grp grouping",
		"place":     "MVIN ©mvi mvin series-part series_part seriespart series_sequence",
		"asin":      "asin audible_asin CDEK",
		"isbn":      "isbn ean barcode",
		"language":  "TLAN TLA language lang",
		"publisher": "TPUB TPB ©pub publisher label organization",
		"abridged":  "abridged edition version format",
	} {
		for _, name := range strings.Fields(names) {
			tagMeans[name] = means
		}
	}
}

func meaning(name string) string {
	name = strings.TrimPrefix(name, "TXXX:")
	if m := tagMeans[name]; m != "" {
		return m
	}
	return tagMeans[lower(name)]
}

// tags reads the tags into the file's hints and gives its cover.
func (f *File) tags(r io.ReaderAt, size int64) ([]byte, error) {
	b, err := tags.ReadBook(io.NewSectionReader(r, 0, size))
	if err != nil && !errors.Is(err, tags.ErrNoTags) {
		return nil, err
	}
	f.Disc, f.Track = b.Disc, b.Track
	for _, c := range b.Chapters {
		f.Chapters = append(f.Chapters, Chapter(c))
	}
	h := &f.Hints
	place := ""
	for _, t := range b.Items {
		if meaning(t.Name) == "place" && place == "" {
			place, _, _ = strings.Cut(t.Value, "/") // 2/5 is the second of five
		}
	}
	for _, t := range b.Items {
		v := clean(t.Value)
		switch meaning(t.Name) {
		case "title":
			h.title(v, FromTag, t.Name)
		case "subtitle":
			h.Subtitles = addHint(h.Subtitles, v, FromTag, t.Name)
		case "author":
			h.Authors = addPeople(h.Authors, v, FromTag, t.Name)
		case "narrator":
			h.Narrators = addPeople(h.Narrators, v, FromTag, t.Name)
		case "series":
			h.series(v, place, FromTag, t.Name)
		case "asin":
			h.asin(v, t.Name)
		case "isbn":
			h.isbn(v, t.Name)
		case "language":
			h.language(v, t.Name)
		case "publisher":
			h.Publishers = addHint(h.Publishers, v, FromTag, t.Name)
		case "abridged":
			h.abridged(v, FromTag, t.Name)
		}
	}
	if b.Picture == nil {
		return nil, nil
	}
	return b.Picture.Data, nil
}
