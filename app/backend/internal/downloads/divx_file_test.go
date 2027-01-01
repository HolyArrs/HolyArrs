package downloads

import "testing"

// A file ending in common is no sign that a torrent holds this file.
func TestTorrentNameDivxEndingIsNoMatch(t *testing.T) {
	if torrentNameMatchesFile("Copper.Valley.2004.DVDRip.DivX-GRP", "Harbor Lights (2019)/Harbor Lights (2019).divx") {
		t.Error("matched on the ending alone")
	}
}
