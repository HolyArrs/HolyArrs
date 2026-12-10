package importer

import (
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

func isSample(path string, p releasename.Result) bool {
	if p.Has("sample") {
		return true
	}
	for _, part := range strings.Split(filepath.ToSlash(strings.ToLower(path)), "/") {
		if part == "sample" || part == "samples" {
			return true
		}
	}
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	for _, w := range strings.FieldsFunc(base, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if w == "sample" {
			return true
		}
	}
	return false
}

func sampleByLength(facts map[string]any, minutes int) bool {
	secs := factInt(facts, "runtime_seconds")
	if secs <= 0 {
		return false
	}
	if secs < 15 {
		return true
	}
	if minutes <= 0 {
		return false
	}
	least := 15
	switch {
	case minutes > 30:
		least = 10 * 60
	case minutes > 10:
		least = 5 * 60
	case minutes > 3:
		least = 90
	}
	return secs < least
}

func lengthWords(secs int) string {
	if secs < 120 {
		return strconv.Itoa(secs) + " seconds"
	}
	return strconv.Itoa(secs/60) + " minutes"
}
