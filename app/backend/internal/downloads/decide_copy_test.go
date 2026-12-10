package downloads

import (
	"encoding/json"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/sources"
)

func TestBuildFileDecisionCopy(t *testing.T) {
	qual := `{"resolution":2160,"source":"bluray","codec":"h265","hdr":["dv"],"audio":{"format":"dts_hd_ma","channels":"5.1"}}`
	info := `{"edition":"IMAX","runtime_minutes":152}`
	got := buildFileDecisionCopy("The.Dark.Knight.2008.IMAX.mkv", 35561900680, qual, info, "E")
	if got.Size != 35561900680 || got.Runtime != 152 {
		t.Fatalf("size/runtime = %d/%d, want 35561900680/152", got.Size, got.Runtime)
	}
	if got.Read == nil || got.Read.Resolution != 2160 || got.Read.Source != "bluray" || got.Read.Group != "E" {
		t.Fatalf("read = %+v", got.Read)
	}
	if len(got.Read.Edition) != 1 || got.Read.Edition[0] != "IMAX" {
		t.Fatalf("edition = %v, want [IMAX]", got.Read.Edition)
	}
}

func TestIncomingReleaseRead(t *testing.T) {
	raw := `{"resolution":{"conf":"sure","value":2160},"source":{"conf":"sure","value":"web_dl"},"hdr":{"conf":"sure","value":["dv","hdr10"]},"codec":{"conf":"sure","value":"h265"},"audio":{"channels":"5.1","format":"ddp","atmos":true},"group":{"conf":"sure","value":"XEBEC"},"edition":["Director's Cut"]}`
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatal(err)
	}
	got := sources.ReadOf(parsed)
	if got == nil || got.Resolution != 2160 || !got.Atmos || got.Group != "XEBEC" {
		t.Fatalf("ReadOf = %+v", got)
	}
	if len(got.Edition) != 1 || got.Edition[0] != "Director's Cut" {
		t.Fatalf("edition = %v, want [Director's Cut]", got.Edition)
	}
}
