package outbound

import "testing"

func TestOriginASCIIOnly(t *testing.T) {
	if Origin("HTTP://QBit:8080/x") != "http://qbit:8080" {
		t.Fatal(Origin("HTTP://QBit:8080/x"))
	}
	// İ folds to i under a Unicode lower-case, but the client dials xn--qbit-swc.
	if Origin("http://qbİt:8080") == Origin("http://qbit:8080") {
		t.Fatal("a non-ASCII host matched an ASCII one")
	}
	if Origin("http://Kodi") == Origin("http://kodi") {
		t.Fatal("Kelvin sign matched k")
	}
	if !ASCIIHost("qbit:8080") || ASCIIHost("qbİt:8080") {
		t.Fatal("ASCIIHost")
	}
}
