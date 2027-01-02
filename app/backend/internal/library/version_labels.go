package library

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// MainLabel is a new title's main copy label: 4K when it is the 4K copy.
func MainLabel(fourK bool) string {
	if fourK {
		return mediafiles.FourKName
	}
	return "Main"
}

// MainLabelFor is the main copy's label: the label asked for when it is a
// usable one, else MainLabel.
func MainLabelFor(fourK bool, label string) string {
	if !fourK {
		if l, err := CleanLabel(label); err == nil && l != "" {
			return l
		}
	}
	return MainLabel(fourK)
}

// ExistingVersionFolderOK says a folder already on disk, named as another
// app named it, can be kept as a Version's folder: the check adding a
// Version with ExistingFolder makes, so the move's plan can make it first.
func ExistingVersionFolderOK(folder string) bool {
	return folder == strings.TrimSpace(folder) && (customFolderOK(folder) || validFolder(folder) && !strings.Contains(folder, "/"))
}

// NewVersionFolderOK says a folder not on disk yet can be a Version's
// folder: a name every system can create, the check adding a Version
// without ExistingFolder makes.
func NewVersionFolderOK(folder string) bool {
	return folder == strings.TrimSpace(folder) && customFolderOK(folder)
}

// customFolderOK says a Version's own folder name is safe: one folder, or
// folders inside grouping folders written with forward slashes, each a
// plain folder name.
func customFolderOK(folder string) bool {
	if len(folder) > 200 || !validFolder(folder) {
		return false
	}
	for _, seg := range strings.Split(folder, "/") {
		if !filepath.IsLocal(seg) || strings.ContainsAny(seg, `:*?"<>|`) || strings.HasSuffix(seg, ".") || reservedName(seg) || strings.IndexFunc(seg, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
			return false
		}
	}
	return true
}

// CleanLabel checks a Version label, which also names a folder ("<show>
// [label]"): at most 40 bytes of plain text, no path or wildcard
// characters, no brackets, no control, direction or zero-width
// characters, no trailing dot, and not a name Windows keeps for devices.
func CleanLabel(l string) (string, error) {
	l = strings.TrimSpace(l)
	if l == "" || len(l) > 40 || !utf8.ValidString(l) || strings.ContainsAny(l, `/\:*?"<>|[]`) || strings.HasSuffix(l, ".") {
		return "", ErrVersionLabel
	}
	for _, r := range l {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			// Cf holds the direction marks and overrides and the zero-width characters.
			return "", ErrVersionLabel
		}
	}
	if reservedName(l) {
		return "", ErrVersionLabel
	}
	return l, nil
}

// reservedName is a device name Windows keeps (CON, NUL, COM1, LPT1, ...),
// also with an extension.
func reservedName(l string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(l), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9'
}
