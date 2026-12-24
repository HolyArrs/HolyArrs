package migrate

import (
	"context"
	"strings"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

const (
	guideMovieName = "{Movie CleanTitle} {(Release Year)} {imdb-{ImdbId}} {edition-{Edition Tags}} {[Custom Formats]}{[Quality Full]}{[MediaInfo 3D]}" +
		"{[MediaInfo VideoDynamicRangeType]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels}][{Mediainfo VideoCodec}]{-Release Group}"
	bitDepthMovieName = "{Movie CleanTitle} {(Release Year)} [imdb-{ImdbId}]{[Custom Formats]}{[Quality Full]}{[MediaInfo VideoDynamicRange]}[{Mediainfo VideoBitDepth}bit] - {Release Group}"
)

func planNaming(t *testing.T, k Kind, naming map[string]any) (*Plan, Item) {
	t.Helper()
	p := BuildPlan([]Input{{ID: 1, Snap: &Snapshot{Kind: k, Naming: naming}}}, Choices{})
	return p, item(t, p, GroupNaming, "naming:"+string(k))
}

// A Radarr name with words that have no exact match comes over as written
// when Settings > Naming takes it, and the item names the words that differ.
// A word cut short or written in another case is the same word.
func TestNamingKeptAsWritten(t *testing.T) {
	for _, c := range []struct{ name, pat, differ string }{
		{"guide", guideMovieName, "{Custom Formats}"},
		{"bit depth", bitDepthMovieName, "{Custom Formats}, {MediaInfo VideoDynamicRange}"},
		{"3D only", "{Movie CleanTitle} {(Release Year)} {[MediaInfo 3D]}{[Quality Full]}", ""},
		{"cut and case", "{Movie Title} {[custom formats:30]}{[Mediainfo VideoDynamicRange]}{[MediaInfo AudioLanguagesAll]}{[Custom Formats]}",
			"{custom formats}, {Mediainfo VideoDynamicRange}, {MediaInfo AudioLanguagesAll}, {Custom Formats}"},
	} {
		p, it := planNaming(t, Radarr, map[string]any{"standardMovieFormat": c.pat, "movieFolderFormat": "{Movie Title} ({Release Year})"})
		if it.Naming["file_pattern"] != c.pat || it.Naming["folder_pattern"] != "{title} ({year})" {
			t.Errorf("%s: naming %v", c.name, it.Naming)
		}
		if n, ok := notMoved(p, "radarr naming.standardMovieFormat"); ok {
			t.Errorf("%s: also listed as not moved: %+v", c.name, n)
		}
		if _, got, _ := strings.Cut(it.Why, "read differently here: "); got != c.differ {
			t.Errorf("%s: why %q, want words %q", c.name, it.Why, c.differ)
		}
	}
}

// An episode name is kept the same way. Its episode code follows the
// multi-episode style, in either case, as in a pattern put in our words.
func TestNamingKeptAsWrittenEpisode(t *testing.T) {
	for _, code := range []string{"S{season:00}E{episode:00}", "s{season:00}e{episode:00}"} {
		_, it := planNaming(t, Sonarr, map[string]any{"standardEpisodeFormat": "{Series Title} - " + code + " - {Episode Title} {[Custom Formats]}{[Quality Full]}"})
		s := mediafiles.NamingDefaults()
		s.EpisodePattern = it.Naming["episode_pattern"]
		f := mediafiles.EpisodeFacts{NameFacts: mediafiles.NameFacts{Title: "Copper Valley", Year: 2025, Step: "1080p_web", Ext: ".mkv"},
			Order: mediafiles.OrderAired, Season: 1, Episodes: []int{2}, Titles: []string{"Flood"}}
		if got, want := mediafiles.EpisodeFile(s, f), "Copper Valley - S01E02 - Flood [WEBDL-1080p].mkv"; got != want {
			t.Errorf("%s: got %q, want %q", code, got, want)
		}
		f.Episodes, f.Titles = []int{2, 3}, []string{"Flood", "Embers"}
		plain := s
		plain.EpisodePattern = "{title} - {episode} - {episode_title} [{quality_full}]"
		if got, want := mediafiles.EpisodeFile(s, f), mediafiles.EpisodeFile(plain, f); got != want {
			t.Errorf("%s, two episodes: got %q, want %q", code, got, want)
		}
	}
}

// A pattern with a word that has no match here is still listed, and the
// reason names that word, not one of the kept ones beside it.
func TestNamingNotKeptAsWritten(t *testing.T) {
	for _, c := range []struct {
		k             Kind
		key, pat, why string
	}{
		{Radarr, "standardMovieFormat", "{Movie Title} {[Custom Formats]} {Movie Collection}", "{Movie Collection}"},
		{Radarr, "standardMovieFormat", "{Movie Title} {[Custom Formats]} {Original Filename}", "{Original Filename}"},
		{Sonarr, "standardEpisodeFormat", "{Series Title} {season:0}x{episode:00} {[Custom Formats]}", "{episode:00}"},
		{Radarr, "standardMovieFormat", "{Movie Title} {MediaInfo Full}", "{MediaInfo Full}"},
		{Radarr, "standardMovieFormat", "{Movie Title} {Album Title}", "{album}"},
		{Radarr, "standardMovieFormat", "{Movie Title}/{Movie Title} {[Custom Formats]}", "folder separator"},
		{Radarr, "standardMovieFormat", "{[Custom Formats]}{[Quality Full]}", "must hold {title}"},
		{Radarr, "movieFolderFormat", "{Movie Title} S{season:00} {[Custom Formats]}", "episode words"},
		{Lidarr, "artistFolderFormat", "{Artist Name} {[Custom Formats]}", "{Custom Formats}"},
	} {
		p := BuildPlan([]Input{{ID: 1, Snap: &Snapshot{Kind: c.k, Naming: map[string]any{c.key: c.pat}}}}, Choices{})
		if n, ok := notMoved(p, string(c.k)+" naming."+c.key); !ok || !strings.Contains(n.Why, c.why) {
			t.Errorf("%s: listed %v %+v", c.pat, ok, n)
		}
	}
}

// The kept pattern is saved by a move, and undo puts the old one back.
func TestNamingKeptAsWrittenApplies(t *testing.T) {
	l := newMoveLabWith(t, func(radarr, _, _ *Snapshot) {
		radarr.Naming = map[string]any{"renameMovies": true, "standardMovieFormat": guideMovieName}
	})
	mv := l.move(t, Choices{})
	if got := lineOf(t, mv.Report, "naming:radarr"); got.Result != ResChanged {
		t.Fatalf("line %+v", got)
	}
	ns, err := mediafiles.ReadNaming(context.Background(), l.st.Read())
	if err != nil || ns.FilePattern != guideMovieName {
		t.Fatalf("pattern %q, %v", ns.FilePattern, err)
	}
	f := mediafiles.NameFacts{Title: "The Matrix", Year: 1999, IMDB: "tt0133093", Step: "1080p_bluray", Audio: "TrueHD", Channels: "7.1", VideoCodec: "x265", Group: "GRP", Ext: ".mkv"}
	if got, want := mediafiles.FileName(ns, f), "The Matrix (1999) {imdb-tt0133093} [Bluray-1080p][TrueHD 7.1][x265]-GRP.mkv"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	l.undo(t, mv.ID)
	if ns, _ := mediafiles.ReadNaming(context.Background(), l.st.Read()); ns.FilePattern != mediafiles.DefaultFilePattern {
		t.Fatalf("after undo: %q", ns.FilePattern)
	}
}
