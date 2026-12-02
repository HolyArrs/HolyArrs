package outbound

import "net/url"

// Origin is a link's scheme://host[:port] for telling whether two links reach
// the same server, or "" when it cannot be read. Only A-Z are lower-cased:
// the HTTP client sends a non-ASCII name to its punycode form, so a full
// Unicode lower-case (İ to i) would match a name it never dials.
func Origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return LowerASCII(u.Scheme + "://" + u.Host)
}

// LowerASCII lower-cases A-Z and leaves every other byte as it is.
func LowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// ASCIIHost says a host is plain ASCII, the only kind an address here may
// carry.
func ASCIIHost(host string) bool {
	for i := 0; i < len(host); i++ {
		if host[i] >= 0x80 {
			return false
		}
	}
	return true
}
