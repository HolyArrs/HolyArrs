package discover

import "testing"

func TestSharedBackdropClientReusesInstance(t *testing.T) {
	first := sharedBackdropClient()
	second := sharedBackdropClient()
	if first == nil {
		t.Fatal("expected non-nil backdrop client")
	}
	if first != second {
		t.Fatal("expected sharedBackdropClient to reuse one *http.Client")
	}
}
