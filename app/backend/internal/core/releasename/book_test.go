package releasename

import (
	"slices"
	"testing"
)

func TestParseBookReleases(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name      string
		authors   []string
		title     string
		series    string
		seriesNum string
		narrators []string
		trailing  string
		langs     []string
		forms     []string
		ebookFmt  string
		audioFmt  string
		bitrate   int
		abridged  *bool
		prod      string
		pack      bool
		video     bool
		year      int
	}{
		{
			name:     "Mara Ellwood - The Salt Lantern (2015) [EPUB]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			forms:    []string{"ebook"},
			ebookFmt: "epub",
			year:     2015,
		},
		{
			name:      "Mara Ellwood - The Salt Lantern (The Tidewater Lamps, Book 1) - Unabridged - Read by Imogen Vale [M4B 128kbps]",
			authors:   []string{"Mara Ellwood"},
			title:     "The Salt Lantern",
			series:    "The Tidewater Lamps",
			seriesNum: "1",
			narrators: []string{"Imogen Vale"},
			forms:     []string{"audiobook"},
			audioFmt:  "m4b",
			bitrate:   128,
			abridged:  &no,
		},
		{
			name:      "Mara Ellwood - The Salt Lantern (Abridged) - Read by Imogen Vale [M4B 128kbps]",
			authors:   []string{"Mara Ellwood"},
			title:     "The Salt Lantern",
			narrators: []string{"Imogen Vale"},
			forms:     []string{"audiobook"},
			audioFmt:  "m4b",
			bitrate:   128,
			abridged:  &yes,
		},
		{
			name:      "Mara Ellwood - The Salt Lantern - Read by Oren Pike and Lucia Marsh [M4B 128kbps]",
			authors:   []string{"Mara Ellwood"},
			title:     "The Salt Lantern",
			narrators: []string{"Oren Pike", "Lucia Marsh"},
			forms:     []string{"audiobook"},
			audioFmt:  "m4b",
			bitrate:   128,
		},
		{
			name:     "Mara Ellwood - The Salt Lantern [Dramatized Adaptation] [MP3 192kbps]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			forms:    []string{"audiobook"},
			audioFmt: "mp3",
			bitrate:  192,
			prod:     "dramatized",
		},
		{
			name:     "Mara Ellwood - The Salt Lantern [MP3 320kbps]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			forms:    []string{"audiobook"},
			audioFmt: "mp3",
			bitrate:  320,
		},
		{
			name:     "Hollis Grane - The Salt Lantern (2008) [EPUB]",
			authors:  []string{"Hollis Grane"},
			title:    "The Salt Lantern",
			forms:    []string{"ebook"},
			ebookFmt: "epub",
			year:     2008,
		},
		{
			name:     "Mara Ellwood - The Salt Lantern (EPUB + M4B) - Imogen Vale",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			trailing: "Imogen Vale",
			forms:    []string{"ebook", "audiobook"},
			ebookFmt: "epub",
			audioFmt: "m4b",
		},
		{
			name:     "Mara Ellwood - The Tidewater Lamps Collection - The Salt Lantern [MP3 64kbps]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			series:   "The Tidewater Lamps",
			forms:    []string{"audiobook"},
			audioFmt: "mp3",
			bitrate:  64,
			pack:     false,
		},
		{
			name:  "The.Salt.Lantern.2015.1080p.WEB-DL.H264-HOLYARRS",
			title: "The Salt Lantern",
			video: true,
			year:  2015,
		},
		{
			name:     "Mara Ellwood - The Tidewater Lamps Books 1-2 - Imogen Vale [M4B 64kbps]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Tidewater Lamps Books 1-2",
			trailing: "Imogen Vale",
			forms:    []string{"audiobook"},
			audioFmt: "m4b",
			bitrate:  64,
			pack:     true,
		},
		{
			name:      "Mara Ellwood - The Drowned Observatory (Tidewater Lamps 2) - Imogen Vale [MP3 64kbps]",
			authors:   []string{"Mara Ellwood"},
			title:     "The Drowned Observatory",
			series:    "Tidewater Lamps",
			seriesNum: "2",
			trailing:  "Imogen Vale",
			forms:     []string{"audiobook"},
			audioFmt:  "mp3",
			bitrate:   64,
		},
		{
			name:      "Ellwood, Mara - Tidewater Lamps 02 - The Drowned Observatory (epub)",
			authors:   []string{"Mara Ellwood"},
			title:     "The Drowned Observatory",
			series:    "Tidewater Lamps",
			seriesNum: "2",
			forms:     []string{"ebook"},
			ebookFmt:  "epub",
		},
		{
			name:     "Mara Ellwood & Tobias Renn - Cartographers of the Quiet Sea [EPUB]",
			authors:  []string{"Mara Ellwood", "Tobias Renn"},
			title:    "Cartographers of the Quiet Sea",
			forms:    []string{"ebook"},
			ebookFmt: "epub",
		},
		{
			name:     "Quillon - A Small Collection of Storms - Sefa Holt [M4B 64kbps]",
			authors:  []string{"Quillon"},
			title:    "A Small Collection of Storms",
			trailing: "Sefa Holt",
			forms:    []string{"audiobook"},
			audioFmt: "m4b",
			bitrate:  64,
			pack:     false,
		},
		{
			name:     "Mara_Ellwood_-_The_Salt_Lantern_(epub)",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			forms:    []string{"ebook"},
			ebookFmt: "epub",
		},
		{
			name:     "The Salt Lantern by Mara Ellwood [ENG / EPUB MOBI]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			langs:    []string{"en"},
			forms:    []string{"ebook"},
			ebookFmt: "epub",
		},
		{
			name:     "Mara Ellwood - The Salt Lantern (German) [EPUB]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			langs:    []string{"de"},
			forms:    []string{"ebook"},
			ebookFmt: "epub",
		},
		{
			name:     "Mara Ellwood - The Salt Lantern [ENG / M4B]",
			authors:  []string{"Mara Ellwood"},
			title:    "The Salt Lantern",
			langs:    []string{"en"},
			forms:    []string{"audiobook"},
			audioFmt: "m4b",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := Parse(tc.name, Hints{Book: true})
			if r.Book == nil {
				t.Fatalf("expected BookInfo")
			}
			b := r.Book
			if !slices.Equal(b.Authors, tc.authors) {
				t.Errorf("authors: got %v, want %v", b.Authors, tc.authors)
			}
			if b.Title != tc.title {
				t.Errorf("title: got %q, want %q", b.Title, tc.title)
			}
			if b.Series != tc.series || b.SeriesNum != tc.seriesNum {
				t.Errorf("series: got (%q, %q), want (%q, %q)", b.Series, b.SeriesNum, tc.series, tc.seriesNum)
			}
			if !slices.Equal(b.Narrators, tc.narrators) {
				t.Errorf("narrators: got %v, want %v", b.Narrators, tc.narrators)
			}
			if b.Trailing != tc.trailing {
				t.Errorf("trailing: got %q, want %q", b.Trailing, tc.trailing)
			}
			if len(tc.langs) > 0 && !slices.Equal(r.Languages, tc.langs) {
				t.Errorf("languages: got %v, want %v", r.Languages, tc.langs)
			}
			if !slices.Equal(b.Forms, tc.forms) {
				t.Errorf("forms: got %v, want %v", b.Forms, tc.forms)
			}
			if b.EbookFmt != tc.ebookFmt || b.AudioFmt != tc.audioFmt {
				t.Errorf("formats: got (%q, %q), want (%q, %q)", b.EbookFmt, b.AudioFmt, tc.ebookFmt, tc.audioFmt)
			}
			if b.Bitrate != tc.bitrate {
				t.Errorf("bitrate: got %d, want %d", b.Bitrate, tc.bitrate)
			}
			if (b.Abridged == nil) != (tc.abridged == nil) || (b.Abridged != nil && *b.Abridged != *tc.abridged) {
				t.Errorf("abridged: got %v, want %v", b.Abridged, tc.abridged)
			}
			if b.Production != tc.prod {
				t.Errorf("production: got %q, want %q", b.Production, tc.prod)
			}
			if b.Pack != tc.pack {
				t.Errorf("pack: got %v, want %v", b.Pack, tc.pack)
			}
			if b.Video != tc.video {
				t.Errorf("video: got %v, want %v", b.Video, tc.video)
			}
			if tc.year != 0 && r.Year.Value != tc.year {
				t.Errorf("year: got %d, want %d", r.Year.Value, tc.year)
			}
		})
	}
}
