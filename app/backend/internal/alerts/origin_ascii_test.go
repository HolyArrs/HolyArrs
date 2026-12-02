package alerts

import "testing"

func TestOriginNonASCIIHost(t *testing.T) {
	if originOf("https://ntfy.examplİ.com") == originOf("https://ntfy.examplI.com") {
		t.Fatal("a non-ASCII host matched the saved ASCII host")
	}
	if CheckWebhookURL("https://hooks.examplİ.com/x", true) == nil || CheckWebhookURL("https://hooks.examplİ.com/x", false) == nil {
		t.Fatal("a non-ASCII host was accepted")
	}
	if CheckWebhookURL("https://hooks.example.com/x", false) != nil {
		t.Fatal("plain address refused")
	}
}
