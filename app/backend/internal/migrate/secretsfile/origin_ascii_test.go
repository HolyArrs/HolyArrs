package secretsfile

import "testing"

func TestHostOfNonASCIIHost(t *testing.T) {
	if hostOf("http://jackİtt:9117") == hostOf("http://jackitt:9117") {
		t.Fatal("a non-ASCII host matched the saved ASCII host")
	}
	if hostOf("HTTP://Jackett:9117/x") != hostOf("http://jackett:9117") {
		t.Fatal("plain addresses changed")
	}
}
