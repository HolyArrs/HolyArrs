package sources

import (
	"context"
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// Reading a .torrent counts as a download on many sites (#1719), so a Source
// that cannot gain from it is asked at most once.
func TestLearn_SourceThatCannotGainIsNotReadAgain(t *testing.T) {
	cases := []struct {
		name          string
		private       bool
		err           error
		limit         int
		first, second int // reads after one search and after two
	}{
		{name: "private torrent", private: true, first: 1, second: 1},
		{name: "slow down", err: ErrLinkSlowDown, first: 1, second: 2},
		{name: "pick limit", limit: 5},
		{name: "dead link", err: errors.New("gone"), first: 3, second: 6},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var lg linkLog
			s := &Searcher{LinkHash: func(_ context.Context, l string, _ domain.Source) (string, bool, error) {
				lg.add(l)
				return hashN(40), c.private, c.err
			}}
			search := func() {
				all := []found{hashless(1, 30), hashless(2, 20), hashless(3, 10)}
				for i := range all {
					all[i].src.ID, all[i].src.Limits.GrabsPerWindow = 7, c.limit
				}
				s.learnHashes(context.Background(), all)
			}
			search()
			if len(lg.links) != c.first {
				t.Fatalf("first search read %d links, want %d", len(lg.links), c.first)
			}
			search()
			if len(lg.links) != c.second {
				t.Fatalf("two searches read %d links, want %d", len(lg.links), c.second)
			}
		})
	}
}

// A private Source does not stop the check for a public one beside it.
func TestLearn_PrivateSourceLeavesOthersAlone(t *testing.T) {
	var lg linkLog
	s := &Searcher{LinkHash: func(_ context.Context, l string, src domain.Source) (string, bool, error) {
		lg.add(l)
		return hashN(41), src.ID == 1, nil
	}}
	all := []found{hashless(1, 90), hashless(2, 80), hashless(3, 20), hashless(4, 10)}
	all[0].src.ID, all[1].src.ID, all[2].src.ID, all[3].src.ID = 1, 1, 2, 2
	s.learnHashes(context.Background(), all)
	if len(lg.links) != 3 || all[2].item.InfoHash == "" || all[3].item.InfoHash == "" || all[1].item.InfoHash != "" {
		t.Fatalf("read %v; hashes %q %q %q", lg.links, all[1].item.InfoHash, all[2].item.InfoHash, all[3].item.InfoHash)
	}
}

// IPTorrents is private in the built-in list, so its links are never read for a hash.
func TestLearn_BuiltInPrivateSiteIsNeverRead(t *testing.T) {
	var lg linkLog
	s := &Searcher{LinkHash: func(_ context.Context, l string, _ domain.Source) (string, bool, error) {
		lg.add(l)
		return hashN(42), false, nil
	}}
	all := []found{hashless(1, 30), hashless(2, 20)}
	all[0].src.Extra = map[string]string{extraSiteKind: "iptorrents"}
	all[1].src.ID, all[1].src.Extra = 9, map[string]string{extraSiteKind: "knaben"}
	s.learnHashes(context.Background(), all)
	if len(lg.links) != 1 || lg.links[0] != all[1].item.Link {
		t.Fatalf("read %v, want only the public site's link", lg.links)
	}
}
