package sources

import "testing"

func TestCheckURLNonASCIIHost(t *testing.T) {
	if _, err := checkURL("http://prowlarİ:9696/1/api"); err == nil {
		t.Fatal("a non-ASCII host was accepted")
	}
	if _, err := checkURL("http://prowlar:9696/1/api"); err != nil {
		t.Fatal(err)
	}
}
