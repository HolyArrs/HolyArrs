package books

import "strings"

// What a form is; the same words as mediafiles.BookEdition.Format.
const (
	Ebook     = "ebook"
	Audiobook = "audiobook"
)

// The kinds of file read, by what is in the file and not by its name.
const (
	EPUB = "epub"
	PDF  = "pdf"
	MOBI = "mobi"
	AZW3 = "azw3"
	M4B  = "m4b" // any MP4 audio: .m4b, .m4a, .mp4
	MP3  = "mp3"
)

// Origin says where a hint came from. A tag is what the file's maker wrote; a
// name is what whoever shared or filed it wrote.
type Origin string

const (
	FromTag        Origin = "tag"
	FromFileName   Origin = "file name"
	FromFolderName Origin = "folder name"
)

// Hint is one thing a file or its name says.
type Hint struct {
	Value string
	From  Origin
	// Field is the tag's own name in the file, such as TALB, ©nam or
	// dc:title; empty for names.
	Field string
}

// SeriesHint is a book series and the book's place in it as written: 2, 1.5,
// 1-3; empty when only the series is named.
type SeriesHint struct {
	Hint
	Place string
}

// Hints are all the things files say about a book. Each list keeps every
// different value, the ones most files agree on first.
type Hints struct {
	Titles    []Hint
	Subtitles []Hint
	// Authors and Narrators hold one person each, as written: a name may be
	// "Mara Ellwood" or "Ellwood, Mara".
	Authors    []Hint
	Narrators  []Hint
	Series     []SeriesHint
	ISBNs      []Hint // 10 or 13 characters with a right check digit
	ASINs      []Hint
	Languages  []Hint // a language code when it could be told, else as written
	Publishers []Hint
	// Abridged holds "abridged" or "unabridged". Empty means nobody says.
	Abridged []Hint
}

// File is what one file holds.
type File struct {
	Path string // slashes, relative to the folder read
	Type string // EPUB, PDF, ...
	Size int64

	Hints Hints
	Cover *Cover

	// The rest is for audio.
	LengthMS int // 0 when not known
	// Bitrate is the file's size over its length in bits a second, not what
	// the file or its name claims; 0 when the length is not known.
	Bitrate  int
	Codec    string // aac, mp3, alac, ...
	Profile  string // AAC-LC, HE-AAC, HE-AACv2 or xHE-AAC; empty for other codecs
	Channels int
	Chapters []Chapter
	// Disc and Track are what the tags say; 0 when they do not.
	Disc, Track int
}

// Cover describes an embedded cover; ReadCover reads the picture itself.
type Cover struct {
	MIME          string
	Width, Height int
	Bytes         int
}

// Chapter is a named place in an audio file.
type Chapter struct {
	Title   string
	StartMS int
}

// Folder is what ReadFolder found.
type Folder struct {
	Books   []Book
	Extras  []Extra
	Refused []RefusedFile
}

// Book is a group of files that belong together.
type Book struct {
	Folder string // relative to the folder read, "" for that folder itself
	Forms  []Form // audiobooks first
	Names  Hints
	Extras []Extra
	// CoverFile is the picture beside the files that looks most like the
	// cover: one named so, else the biggest. Empty when there is none.
	CoverFile string
}

// Form is one readable or playable copy of a book.
type Form struct {
	Format string // Ebook or Audiobook
	Type   string // EPUB, MP3, ...
	Parts  []Part // in playing order; an ebook has one

	Size     int64
	LengthMS int // all parts together; 0 when that of any part is not known
	Bitrate  int // as in File, over all parts
	// Hints are those of all parts. The title tag of a part in a set is its
	// chapter's, and is only here when all parts share it.
	Hints  Hints
	Doubts []Doubt
}

// Part is one file of a form and its place. Disc and Track in Place are the
// ones used for the order; those the tags name are in File.
type Part struct {
	File
	Place Place
}

// Place is where a part belongs; 0 for what is not known or not used.
type Place struct{ Part, Disc, Track int }

// DoubtKind is something about a form that needs a second look.
type DoubtKind string

const (
	// OrderDiffers: the file names and the tags give two different orders.
	// The parts are in the order of the names.
	OrderDiffers DoubtKind = "order_differs"
	// OrderUnsure: neither names nor tags number the parts; they are sorted by name.
	OrderUnsure DoubtKind = "order_unsure"
	// PartMissing: the numbers of the parts have a gap.
	PartMissing DoubtKind = "part_missing"
	// PartRefused: a file that looks like a part could not be read.
	PartRefused DoubtKind = "part_refused"
	// SeveralBooks: the form may hold more than one book, such as a trilogy in
	// one file. It is never cut.
	SeveralBooks DoubtKind = "several_books"
	// TitlesDiffer: the title of this form and that of another form of the book
	// share only a piece. The rest can be a subtitle, or the title of another
	// book of the series.
	TitlesDiffer DoubtKind = "titles_differ"
	// NarratorsDiffer: the parts name different narrators.
	NarratorsDiffer DoubtKind = "narrators_differ"
	// AlbumsDiffer: the parts name different books, but their names run on.
	AlbumsDiffer DoubtKind = "albums_differ"
)

// Doubt is one reason to look again, with the evidence for it.
type Doubt struct {
	Kind   DoubtKind
	Detail string
}

// The kinds of extra.
const (
	ExtraPicture = "picture"
	ExtraPDF     = "pdf" // a pdf beside an audiobook: maps and tables, not the ebook
	ExtraCue     = "cue"
	ExtraNote    = "note" // nfo, txt
	ExtraOther   = "other"
)

// Extra is a file that goes with a book but is not one.
type Extra struct {
	Path string
	Kind string
	Size int64
}

// Why says why a file was refused.
type Why string

const (
	// Unsupported: not a kind of book file that is read, or not the kind its
	// name says.
	Unsupported Why = "unsupported"
	// Damaged: broken or cut short.
	Damaged Why = "damaged"
	// Locked: encrypted or copy protected.
	Locked Why = "locked"
	// PastLimit: it would take more memory or reading than any real book.
	PastLimit Why = "past_limit"
	// Unreadable: the disk or its permissions refused.
	Unreadable Why = "unreadable"
)

// Refusal is the error for a file that is not read.
type Refusal struct {
	Why    Why
	Detail string
	Err    error // what the disk said, for Unreadable
}

func (r *Refusal) Error() string { return string(r.Why) + ": " + r.Detail }
func (r *Refusal) Unwrap() error { return r.Err }

func refuse(why Why, detail string) error { return &Refusal{Why: why, Detail: detail} }

// RefusedFile is a file with its refusal.
type RefusedFile struct {
	Path string
	Size int64
	Refusal
	// Hints are what a locked file still says about itself.
	Hints Hints
}

// bitrate is size over length in bits a second.
func bitrate(size int64, ms int) int {
	if ms <= 0 {
		return 0
	}
	return int(float64(size) * 8000 / float64(ms))
}

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
