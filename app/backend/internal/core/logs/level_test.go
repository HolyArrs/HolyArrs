package logs

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]string{"error": "error", "Warn": "warn", "warning": "warn", "info": "info", "": "info", " verbose ": "verbose"} {
		if got, ok := ParseLevel(in); !ok || got != want {
			t.Errorf("ParseLevel(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if got, ok := ParseLevel("loud"); ok || got != "info" {
		t.Errorf("ParseLevel(loud) = %q, %v; want info, false", got, ok)
	}
}

// Each level writes what it should and nothing below it; Verbosef adds a
// line only at Verbose. Not parallel: the level is shared.
func TestWriteLevels(t *testing.T) {
	defer SetLevel("info")
	cases := []struct {
		level string
		want  []string // which of: ordinary, warning, error, verbose
	}{
		{"error", []string{"error"}},
		{"warn", []string{"warning", "error"}},
		{"info", []string{"ordinary", "warning", "error"}},
		{"verbose", []string{"ordinary", "warning", "error", "verbose"}},
	}
	for _, c := range cases {
		dir := t.TempDir()
		l, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		prev := log.Writer()
		log.SetOutput(l)
		SetLevel(c.level)
		log.Printf("feed checked ok")
		log.Printf("retrying the feed")
		log.Printf("feed failed: no answer")
		Verbosef("file %s", "a.mkv")
		log.SetOutput(prev)
		_ = l.Close()
		b, _ := os.ReadFile(filepath.Join(dir, FileName))
		got := string(b)
		for kind, text := range map[string]string{"ordinary": "feed checked ok", "warning": "retrying", "error": "feed failed", "verbose": "verbose: file a.mkv"} {
			has := strings.Contains(got, text)
			want := false
			for _, w := range c.want {
				want = want || w == kind
			}
			if has != want {
				t.Errorf("level %s: %s line written = %v, want %v\n%s", c.level, kind, has, want, got)
			}
		}
	}
}

func TestSetLevelUnknownMeansInfo(t *testing.T) {
	defer SetLevel("info")
	SetLevel("verbose")
	SetLevel("nonsense")
	if CurrentLevel() != "info" {
		t.Fatalf("level %s", CurrentLevel())
	}
}

// The owner reset code line reaches the container output at every level.
func TestResetCodeAlwaysWritten(t *testing.T) {
	defer SetLevel("info")
	for _, lv := range []string{"error", "warn"} {
		SetLevel(lv)
		if !allowed("2026/12/01 01:00:00 OWNER RESET CODE: ABCD-EFGH (works once, for 15 minutes)") {
			t.Fatalf("%s drops the reset code line", lv)
		}
		if allowed("2026/12/01 01:00:00 feed checked ok") {
			t.Fatalf("%s writes an ordinary line", lv)
		}
	}
}
