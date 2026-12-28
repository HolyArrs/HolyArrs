package releasename

import (
	"slices"
	"strings"
)

// splitTagPairs splits a word like "WEBDL-1080p" or "Bluray-720p" (the
// old apps' quality word) into its two tags, and a list
// like "HEVC/2160p" into its parts; other words stay as they are.
func splitTagPairs(toks []string) []string {
	out := make([]string, 0, len(toks))
	for _, t := range toks {
		if a, b, ok := strings.Cut(t, "-"); ok && a != "" && b != "" && !tagWords[strings.ToLower(t)] && (isTag(a) || isOldAppSource(a) || strings.EqualFold(a, "hybrid")) && tagRun(b) {
			out = append(out, a)
			out = append(out, strings.Split(b, "-")...)
			continue
		}
		if parts := specList(t); parts != nil {
			out = append(out, parts...)
			continue
		}
		out = append(out, t)
	}
	return out
}

// specList cuts a word Russian trackers join with "/" or "," ("265/2160p" of
// "[H.265/2160p]", "HEVC/2160p/HDR", "HDR10,") when one part is a written
// resolution, a codec or an HDR word; nil for any other word, so "AC/DC" and
// "Ukr/Eng" stay whole. "4K" alone does not count: a title or an edition can
// follow it ("4K, Remaster").
func specList(tok string) []string {
	if !strings.ContainsAny(tok, "/,") {
		return nil
	}
	parts := strings.FieldsFunc(tok, func(c rune) bool { return c == '/' || c == ',' })
	if slices.ContainsFunc(parts, func(p string) bool {
		p = strings.ToLower(p)
		return reResAny.MatchString(p) || codecWords[p] != "" || hdrWords[p]
	}) {
		return parts
	}
	return nil
}

var hdrWords = setOf("hdr", "hdr10", "hdr10+", "hdr10plus", "hlg", "dv", "dovi")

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
