package releasename

import "strings"

// splitTagPairs splits a word like "WEBDL-1080p" or "Bluray-720p" (the
// old apps' quality word) or a codec and resolution pair into its two tags;
// other words stay as they are.
func splitTagPairs(toks []string) []string {
	out := make([]string, 0, len(toks))
	for _, t := range toks {
		if a, b, ok := strings.Cut(t, "-"); ok && a != "" && b != "" && !tagWords[strings.ToLower(t)] && (isTag(a) || isOldAppSource(a) || strings.EqualFold(a, "hybrid")) && tagRun(b) {
			out = append(out, a)
			out = append(out, strings.Split(b, "-")...)
			continue
		}
		if a, b, ok := codecRes(t); ok {
			out = append(out, a, b)
			continue
		}
		out = append(out, t)
	}
	return out
}

// pairCodecs are the codec words a tracker joins to a resolution with "/":
// "H.265/2160p" reaches here as "H" and "265/2160p".
var pairCodecs = map[string]bool{"h": true, "264": true, "265": true, "h264": true, "h265": true, "x264": true, "x265": true, "hevc": true, "avc": true, "av1": true}

// codecRes cuts "265/2160p" or "1080p/H" at its slash. One side is a codec and
// the other a resolution: "1080p/2160p" names two, so it stays one word.
func codecRes(tok string) (string, string, bool) {
	a, b, ok := strings.Cut(tok, "/")
	codec := func(s string) bool { return pairCodecs[strings.ToLower(s)] }
	res := func(s string) bool { return reResAny.MatchString(strings.ToLower(s)) }
	return a, b, ok && (codec(a) && res(b) || res(a) && codec(b))
}

// tagRun says every dash-joined part of s is a tag ("Remux-2160p").
func tagRun(s string) bool {
	for p := range strings.SplitSeq(s, "-") {
		if p == "" || !isTag(p) && !isOldAppSource(p) {
			return false
		}
	}
	return true
}

// isOldAppSource is a source word only the old apps' quality names use.
func isOldAppSource(tok string) bool {
	switch strings.ToLower(tok) {
	case "webdl", "bluray", "remux", "hdtv", "sdtv", "webrip":
		return true
	}
	return false
}
