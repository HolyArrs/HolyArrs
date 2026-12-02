package migrate

import "testing"

// İ lower-cases to i, but the HTTP client dials xn--qbit-swc: the two must not
// count as one server, and an imported address may not carry such a name.
func TestOriginNonASCIIHost(t *testing.T) {
	if originOf("http://qbİt:8080") == originOf("http://qbit:8080") {
		t.Fatal("a non-ASCII host matched the saved ASCII host")
	}
	if hostURL("qbİt", 8080, false, "") != "" || webURL("http://qbİt:8080") != "" {
		t.Fatal("an imported address kept a non-ASCII host")
	}
	if originOf("HTTP://QBIT") != originOf("http://qbit:80") || hostURL("qbit", 8080, false, "") == "" {
		t.Fatal("plain addresses changed")
	}
}
