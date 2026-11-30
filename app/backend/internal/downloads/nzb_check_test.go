package downloads

import "testing"

func TestCheckNZB(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		ok   bool
	}{
		{"plain", `<?xml version="1.0"?><nzb xmlns="x"></nzb>`, true},
		{"bom and blank lines", "\xef\xbb\xbf\r\n<?xml version=\"1.0\"?>\n<!DOCTYPE nzb PUBLIC \"a\" \"b\">\n<nzb></nzb>", true},
		{"html page", `<!DOCTYPE html><html><body>Too many requests</body></html>`, false},
		{"newznab error", `<?xml version="1.0"?><error code="429" description="Request limit reached"/>`, false},
		{"empty-ish", "  ", false},
	} {
		if err := checkNZB([]byte(c.in)); (err == nil) != c.ok {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
}

func TestCheckNZBIsNotFinal(t *testing.T) {
	err := checkNZB([]byte(`<html>limit</html>`))
	if f, ok := err.(interface{ Final() bool }); ok && f.Final() {
		t.Fatal("a non-NZB answer must stay retryable")
	}
}
