package releasename

import (
	"html"
	"regexp"
	"strings"
)

// reHTMLCode is a whole HTML code, with its ";". Without one, a word such as
// "Me&not" would be read as a code.
var reHTMLCode = regexp.MustCompile(`&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[a-zA-Z][a-zA-Z0-9]{1,31});`)

// decodeHTMLCodes turns the HTML codes some listings leave in a name
// ("Ang&egrave;le") into their letters.
func decodeHTMLCodes(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return reHTMLCode.ReplaceAllStringFunc(s, html.UnescapeString)
}
