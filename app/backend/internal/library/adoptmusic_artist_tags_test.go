package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

type artistTagMusic struct {
	*fakeMusic
	searches  int
	searchErr error
}

func (m *artistTagMusic) SearchArtists(ctx context.Context, name string) ([]metadata.Artist, error) {
	m.searches++
	if m.searchErr != nil {
		return nil, m.searchErr
	}
	return m.fakeMusic.SearchArtists(ctx, name)
}

func TestMusicAdoptPrefersTaggedArtist(t *testing.T) {
	_, s, fm, lf := musicService(t)
	a := fm.artists[labArtist]
	a.Name = "Twin"
	fm.artists[labArtist] = a
	fm.artists["e0000000-0000-4000-8000-000000000002"] = metadata.Artist{MBID: "e0000000-0000-4000-8000-000000000002", Name: "Twin"}
	flacFile(t, filepath.Join(lf.Path, "Twin", "Old Days (2010)", "01.flac"), 200000, 0, "MUSICBRAINZ_ARTISTID="+labArtist, "TITLE=Song 1", "TRACKNUMBER=1")
	m := &artistTagMusic{fakeMusic: fm, searchErr: errors.New("name search must not run for a tagged artist")}
	p, err := PlanMusicAdoptFrom(context.Background(), s.Read(), m, lf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Folders) != 1 {
		t.Fatalf("plan: %+v", p)
	}
	c := p.Folders[0]
	if c.Match == nil || c.Match.ID != "mbid:"+labArtist || c.Status != "matched" || c.Match.Name != "Twin" {
		t.Fatalf("tagged artist: %+v", c)
	}
	if m.searches != 0 {
		t.Fatalf("tagged artist made %d name searches", m.searches)
	}
	lookups := 0
	for _, call := range fm.calls {
		if strings.HasPrefix(call, "artist:") {
			lookups++
		}
	}
	if lookups != 1 {
		t.Fatalf("tagged artist looked up %d times", lookups)
	}
}

func TestMusicAdoptArtistTagFallbacks(t *testing.T) {
	const other = "e0000000-0000-4000-8000-000000000002"
	const unknown = "e0000000-0000-4000-8000-000000000003"
	for _, tc := range []struct {
		name                          string
		tags                          []string
		noTags, broken, differentName bool
		lookupErr                     error
		status                        string
		searches                      int
	}{
		{name: "untagged", tags: []string{""}, status: "matched", searches: 1},
		{name: "malformed ID", tags: []string{"invalid"}, status: "matched", searches: 1},
		{name: "unreadable tags", tags: []string{""}, broken: true, status: "matched", searches: 1},
		{name: "reading tags disabled", tags: []string{other}, noTags: true, status: "matched", searches: 1},
		{name: "tag in second file", tags: []string{"", labArtist}, status: "matched"},
		{name: "shared artist with guest", tags: []string{other + "; " + labArtist, labArtist}, status: "matched"},
		{name: "conflicting files", tags: []string{labArtist, other}, status: "unmatched"},
		{name: "multiple artists unresolved", tags: []string{labArtist + "; " + other}, status: "unmatched"},
		{name: "two file sample", tags: []string{labArtist, labArtist, other}, status: "matched"},
		{name: "unknown artist ID", tags: []string{unknown}, status: "unmatched"},
		{name: "metadata down", tags: []string{labArtist}, lookupErr: metadata.ErrServiceUnavailable, status: NotLookedUp},
		{name: "folder name differs", tags: []string{labArtist}, differentName: true, status: "matched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, s, fm, lf := musicService(t)
			fm.artists[other] = metadata.Artist{MBID: other, Name: "Guest"}
			fm.err = tc.lookupErr
			if tc.noTags {
				ns := mediafiles.NamingDefaults()
				ns.MusicReadTags = false
				if err := mediafiles.PutNamingSettings(context.Background(), s, ns, domain.System); err != nil {
					t.Fatal(err)
				}
			}
			folder := "Lab Band"
			if tc.differentName {
				folder = "Unrecognisable folder"
			}
			for i, tag := range tc.tags {
				p := filepath.Join(lf.Path, folder, "Old Days (2010)", string(rune('a'+i))+".flac")
				if tc.broken {
					writeFile(t, p, "broken audio")
				} else {
					flacFile(t, p, 200000, 0, "MUSICBRAINZ_ARTISTID="+tag, "TITLE=Song 1", "TRACKNUMBER=1")
				}
			}
			m := &artistTagMusic{fakeMusic: fm}
			p, err := PlanMusicAdoptFrom(context.Background(), s.Read(), m, lf.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Folders) != 1 {
				t.Fatalf("plan: %+v", p)
			}
			c := p.Folders[0]
			if c.Status != tc.status || m.searches != tc.searches {
				t.Fatalf("artist: %+v, searches %d", c, m.searches)
			}
			if tc.status == "matched" {
				if c.Match == nil || c.Match.ID != "mbid:"+labArtist || c.Match.Score != 1 {
					t.Fatalf("match: %+v", c)
				}
			} else if c.Match != nil {
				t.Fatalf("unexpected match: %+v", c)
			}
			if tc.lookupErr != nil && p.Warning == "" {
				t.Fatal("metadata failure lost its warning")
			}
		})
	}
}

func TestMusicAdoptArtistTagsSkipHiddenFilesAndLinks(t *testing.T) {
	_, s, fm, lf := musicService(t)
	const other = "e0000000-0000-4000-8000-000000000002"
	fm.artists[other] = metadata.Artist{MBID: other, Name: "Other artist"}
	outside := filepath.Join(t.TempDir(), "outside.flac")
	flacFile(t, outside, 200000, 0, "MUSICBRAINZ_ARTISTID="+other)
	flacFile(t, filepath.Join(lf.Path, "Lab Band", ".hidden", "hidden.flac"), 200000, 0, "MUSICBRAINZ_ARTISTID="+other)
	flacFile(t, filepath.Join(lf.Path, "Lab Band", "Old Days (2010)", "01.flac"), 200000, 0, "MUSICBRAINZ_ARTISTID="+labArtist)
	if err := os.Symlink(outside, filepath.Join(lf.Path, "Lab Band", "00-link.flac")); err != nil {
		t.Fatal(err)
	}
	m := &artistTagMusic{fakeMusic: fm}
	p, err := PlanMusicAdoptFrom(context.Background(), s.Read(), m, lf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Folders) != 1 || p.Folders[0].Match == nil || p.Folders[0].Match.ID != "mbid:"+labArtist || m.searches != 0 {
		t.Fatalf("plan: %+v, searches %d", p, m.searches)
	}
}
