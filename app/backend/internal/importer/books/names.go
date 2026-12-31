package books

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const numberWord = `one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve`

var (
	discMark = regexp.MustCompile(`(?i)\b(?:cd|disc|disk) ?[-#.]? ?(\d{1,3}|` + numberWord + `)\b(?: ?(?:of|/) ?\d{1,3}\b)?`)
	partMark = regexp.MustCompile(`(?i)\b(?:part|pt) ?[-#.]? ?(\d{1,3}|` + numberWord + `)\b(?: ?(?:of|/) ?\d{1,3}\b)?`)
	apart    = regexp.MustCompile(`\s*(?::|;|,|\s[-–]\s|[()\[\]{}])\s*`)
	digits   = regexp.MustCompile(`\d{1,6}`)
	noise    = regexp.MustCompile(`(?i)\b(?:unabridged|abridged|audiobook|audio book|ebook|retail|\d{2,3} ?kbps|\d{2,3}k|mp3|m4b|epub|pdf|mobi|azw3|chapter|chapters|track)\b`)
)

// holders are folders that only sort a book's files by kind.
var holders = []string{"audio", "audiobook", "audiobooks", "audio book", "mp3", "m4b", "ebook", "ebooks", "epub", "pdf", "mobi", "azw3",
	"kindle", "text", "extra", "extras", "bonus", "scans", "artwork", "cover", "covers", "images"}

// spaced turns the marks some names use for spaces into spaces.
func spaced(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	if !strings.Contains(s, " ") {
		s = strings.ReplaceAll(s, ".", " ")
	}
	return strings.Join(strings.Fields(s), " ")
}

func markNumber(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return 1 + slices.Index(strings.Split(numberWord, "|"), strings.ToLower(s))
}

// mark finds a disc or part number in a name.
func mark(re *regexp.Regexp, s string) (n int, at []int) {
	m := re.FindStringSubmatchIndex(s)
	if m == nil {
		return 0, nil
	}
	return markNumber(s[m[2]:m[3]]), m[:2]
}

// key is a title made comparable: small letters without accents, signs or a
// leading article.
func key(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ReplaceAll(strings.ToLower(s), "&", " and ")) {
		switch {
		case unicode.Is(unicode.Mn, r) || r == '\'' || r == '’':
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	w := strings.Fields(b.String())
	if len(w) > 1 && (w[0] == "the" || w[0] == "a" || w[0] == "an") {
		w = w[1:]
	}
	return strings.Join(w, " ")
}

// plainKey is the key of a title without brackets, what it says about the
// copy, and disc and part numbers.
func plainKey(s string) string {
	s = spaced(s)
	if t := inBrackets.ReplaceAllString(s, ""); strings.TrimSpace(t) != "" {
		s = t
	}
	s = partMark.ReplaceAllString(discMark.ReplaceAllString(s, " "), " ")
	return key(noise.ReplaceAllString(s, " "))
}

// stemKey is plainKey without any number, to see which names run on.
func stemKey(s string) string { return key(digits.ReplaceAllString(plainKey(s), " ")) }

// home is the folder of the book a file belongs to, seen from the folder the
// file is in: disc and part folders and those that only sort by kind are left
// out. It is a name for grouping and need not exist: "Night Ferry CD1" and
// "Night Ferry CD2" both give "Night Ferry". marked is the folder that gave
// such a name, "" when the name is a folder's own.
func home(dir string) (name string, at Place, marked string) {
	for dir != "" {
		base, up := spaced(path.Base(dir)), path.Dir(dir)
		if up == "." {
			up = ""
		}
		if slices.Contains(holders, strings.ToLower(base)) {
			dir = up
			continue
		}
		re, to := discMark, &at.Disc
		n, pos := mark(re, base)
		if pos == nil {
			re, to = partMark, &at.Part
			n, pos = mark(re, base)
		}
		if number, err := strconv.Atoi(base); pos == nil && err == nil && number > 0 && number < 100 {
			n, pos, to = number, []int{0, len(base)}, &at.Disc
		}
		if pos == nil || *to != 0 {
			return dir, at, ""
		}
		rest := strings.Trim(base[:pos[0]], " -,.([")
		if pos[0] > 0 && strings.Trim(base[pos[1]:], " -,.)]") != "" {
			return dir, at, "" // in the middle of a title
		}
		*to = n
		if rest != "" && !agree(rest, path.Base(up)) {
			return path.Join(up, rest), at, dir
		}
		dir = up
	}
	return dir, at, ""
}

// NaturalOrder sorts numbers in names by their value: 2 before 10.
func NaturalOrder(a, b string) int {
	x, y := strings.ToLower(a), strings.ToLower(b)
	for x != "" && y != "" {
		if isDigit(x[0]) && isDigit(y[0]) {
			nx, ny := run(x), run(y)
			vx, vy := strings.TrimLeft(x[:nx], "0"), strings.TrimLeft(y[:ny], "0")
			if len(vx) != len(vy) {
				return len(vx) - len(vy)
			}
			if c := strings.Compare(vx, vy); c != 0 {
				return c
			}
			x, y = x[nx:], y[ny:]
			continue
		}
		if x[0] != y[0] {
			return int(x[0]) - int(y[0])
		}
		x, y = x[1:], y[1:]
	}
	if len(x) != len(y) {
		return len(x) - len(y)
	}
	return strings.Compare(a, b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func run(s string) int {
	n := 0
	for n < len(s) && isDigit(s[n]) {
		n++
	}
	return n
}
