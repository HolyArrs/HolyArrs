package downloads

import (
	"bytes"
	"encoding/xml"
	"errors"
	"regexp"
)

var nzbErrorTag = regexp.MustCompile(`(?s)<error\b[^>]*\bdescription="([^"]*)"`)

// checkNZB refuses a fetched file that is not an NZB, such as a page or a
// Newznab error some indexers answer with a normal status. SABnzbd would only
// say "not well-formed", so the Release gets a plain reason instead. Often a
// one-off limit page, so the Release is tried again and not turned down.
func checkNZB(b []byte) error {
	t := bytes.TrimLeft(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), " \t\r\n")
	head := t
	if len(head) > 4096 {
		head = head[:4096]
	}
	if bytes.Contains(bytes.ToLower(head), []byte("<nzb")) {
		return nil
	}
	if m := nzbErrorTag.FindSubmatch(t); m != nil {
		var s string
		_ = xml.Unmarshal([]byte("<a>"+string(m[1])+"</a>"), &s)
		if s == "" {
			s = string(m[1])
		}
		return errors.New("the Source answered with an error instead of the NZB: " + s)
	}
	return errors.New("the Source answered with something other than an NZB file (a page or an error), so it was not sent to SABnzbd")
}
