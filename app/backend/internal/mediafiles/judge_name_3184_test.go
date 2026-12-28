package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// The file inspection also corrects a name whose quality words are joined
// ("[1080p, HEVC, SDR]", "[H.265/2160p]") (#3184).
func TestIssue3184InspectedFactsInAJoinedList(t *testing.T) {
	for _, c := range []struct {
		name, codec, res, wantCodec string
		wantRes                     int
	}{
		{"MobLand S02E01 WEB-DL [1080p, HEVC, SDR]", "av1", "1080p", "av1", 1080},
		{"MobLand S02E01 WEB-DL [HEVC/2160p/HDR]", "h264", "1080p", "h264", 1080},
		{"MobLand S02E01 WEB-DL [HEVC/2160p]", "hevc", "2160p", "h265", 2160},
	} {
		n := JudgeName(c.name, map[string]any{"video_codec": c.codec, "resolution": c.res})
		if p := releasename.Parse(n, releasename.Hints{}); p.Codec.Value != c.wantCodec || p.Resolution.Value != c.wantRes {
			t.Errorf("%q: judged as %q, %dp %s", c.name, n, p.Resolution.Value, p.Codec.Value)
		}
	}
}
