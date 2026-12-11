package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
)

func TestBuildsSignedPacks(t *testing.T) {
	front, out := t.TempDir(), t.TempDir()
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBP"), make([]byte, 20)...)
	write := func(rel string, b []byte) {
		p := filepath.Join(front, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range themeIDs {
		write("src/lib/accounts/themes/"+id+".json", []byte(`{"format":1,"id":"`+id+`","name":"`+id+`","version":"1","light":{"bg":"#fff"}}`))
		write("static/themes/cards/"+id+"-light.webp", webp)
		write("static/themes/cards/"+id+"-dark.webp", webp)
	}
	write("static/themes/ocean/light.webp", webp)
	write("static/themes/ocean/fish/betta.webp", webp)
	key := filepath.Join(t.TempDir(), "k")
	if err := run(front, out, key, true, "1.2.3", "", 7); err != nil {
		t.Fatal(err)
	}
	priv, err := loadKey(key, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(out, "themes.json"))
	l, err := plugins.VerifyList(priv.Public().(ed25519.PublicKey), raw, plugins.KindThemes, 0)
	if err != nil || l.Counter != 7 || len(l.Entries) != len(themeIDs) {
		t.Fatalf("list %+v err %v", l, err)
	}
	pack, err := os.ReadFile(filepath.Join(out, "themes", "ocean-1.2.3.theme"))
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(pack), int64(len(pack)))
	got := map[string]bool{}
	for _, f := range zr.File {
		got[f.Name] = true
	}
	for _, want := range []string{"theme.json", "assets/light.webp", "assets/fish/betta.webp", "assets/card-light.webp", "assets/card-dark.webp"} {
		if !got[want] {
			t.Errorf("ocean pack lacks %s: %v", want, got)
		}
	}
	if err := run(front, t.TempDir(), filepath.Join(t.TempDir(), "missing"), false, "1.0.0", "", 1); err == nil {
		t.Fatal("ran without a key")
	}
}
