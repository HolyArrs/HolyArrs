package translate

import "testing"

func TestCheckAddressNonASCIIHost(t *testing.T) {
	if CheckAddress("http://deeplİ:8080") == nil {
		t.Fatal("a non-ASCII host was accepted")
	}
	if CheckAddress("http://deepl:8080") != nil {
		t.Fatal("plain address refused")
	}
}
