package secretsfile

import (
	"context"
	"testing"
)

// A key padded in the file is stored without the padding, so applying the
// same file again changes nothing and does not pause the downloader.
func TestPaddedKeyApplyIsIdempotent(t *testing.T) {
	ctx := context.Background()
	d := deps(t)
	f := parse(t, "version: 1\nsabnzbd:\n  address: http://sabnzbd:8080\n  api_key: \"  padded-key  \"\n  allow_local_network: true\n")
	if ls := Apply(ctx, d, f, false); !AllOK(ls) {
		t.Fatalf("import: %v", ls)
	}
	again := Apply(ctx, d, f, true)
	if !AllOK(again) || results(again)["sabnzbd"] != Unchanged {
		t.Fatalf("repeat: %v", again)
	}
}
