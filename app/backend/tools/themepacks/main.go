// Command themepacks builds the theme packs for the theme repo: one .theme
// per theme from the web app's theme files and pictures, a signed
// themes.json, and an offline bundle with both.
//
//	go run ./app/backend/tools/themepacks -frontend app/frontend -out <dist> -key <seed file> [-new-key]
//
// The key file holds a base64 ed25519 seed. With -new-key a missing file is
// made: a throwaway key for local tests, never the release key.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/plugins"
)

// themeIDs are the themes that move from the app into the theme repo.
var themeIDs = []string{"retro", "cyberpunk", "matrix", "glass", "christmas", "ocean"}

// fixedTime keeps the zips the same from run to run.
var fixedTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func main() {
	front := flag.String("frontend", "app/frontend", "the web app folder")
	out := flag.String("out", "", "folder to write themes.json, themes/*.theme and the bundle to")
	keyPath := flag.String("key", "", "file with the base64 ed25519 seed that signs themes.json")
	newKey := flag.Bool("new-key", false, "make a throwaway key when -key does not exist")
	version := flag.String("version", "1.0.0", "version of every pack")
	minApp := flag.String("min-app", "", "oldest app version that can use the packs (optional)")
	counter := flag.Uint64("counter", uint64(time.Now().Unix()), "list counter; must rise with every publish")
	flag.Parse()
	if *out == "" || *keyPath == "" {
		fmt.Fprintln(os.Stderr, "-out and -key are required")
		os.Exit(2)
	}
	if err := run(*front, *out, *keyPath, *newKey, *version, *minApp, *counter); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(front, out, keyPath string, newKey bool, version, minApp string, counter uint64) error {
	priv, err := loadKey(keyPath, newKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(out, "themes"), 0o755); err != nil {
		return err
	}
	var entries []plugins.Entry
	packs := map[string][]byte{}
	for _, id := range themeIDs {
		pack, name, err := buildPack(front, id, version)
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		file := id + "-" + version + ".theme"
		if err := os.WriteFile(filepath.Join(out, "themes", file), pack, 0o644); err != nil {
			return err
		}
		packs[file] = pack
		s := sha256.Sum256(pack)
		entries = append(entries, plugins.Entry{ID: id, Version: version, SHA256: hex.EncodeToString(s[:]), Size: int64(len(pack)), Name: name, MinAppVersion: minApp})
		fmt.Printf("%-10s %8d bytes  sha256 %s\n", id, len(pack), hex.EncodeToString(s[:]))
	}
	list, err := plugins.SignList(priv, plugins.List{Kind: plugins.KindThemes, Counter: counter, Entries: entries})
	if err != nil {
		return err
	}
	// Check it the way the app will before writing it.
	if _, err := plugins.VerifyList(priv.Public().(ed25519.PublicKey), list, plugins.KindThemes, 0); err != nil {
		return fmt.Errorf("the app would refuse this list: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out, "themes.json"), list, 0o644); err != nil {
		return err
	}
	bundle := map[string][]byte{"themes.json": list}
	for k, v := range packs {
		bundle[k] = v
	}
	bz, err := zipFiles(bundle)
	if err != nil {
		return err
	}
	name := "holyarrs-themes-" + time.Now().UTC().Format("2006-01-02") + ".zip"
	if err := os.WriteFile(filepath.Join(out, name), bz, 0o644); err != nil {
		return err
	}
	fmt.Printf("themes.json counter %d, bundle %s (%d bytes)\n", counter, name, len(bz))
	fmt.Println("public key:", base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
	return nil
}

// buildPack zips one theme: theme.json, its pictures and videos under
// assets/, and its two picker cards as assets/card-light.webp and
// assets/card-dark.webp.
func buildPack(front, id, version string) ([]byte, string, error) {
	raw, err := os.ReadFile(filepath.Join(front, "src", "lib", "accounts", "themes", id+".json"))
	if err != nil {
		return nil, "", err
	}
	var theme map[string]any
	if err := json.Unmarshal(raw, &theme); err != nil {
		return nil, "", err
	}
	if theme["id"] != id {
		return nil, "", fmt.Errorf("theme file id is %v", theme["id"])
	}
	theme["version"] = version
	tj, err := json.MarshalIndent(theme, "", "\t")
	if err != nil {
		return nil, "", err
	}
	name, _ := theme["name"].(string)
	files := map[string][]byte{"theme.json": tj}
	dir := filepath.Join(front, "static", "themes", id)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		files["assets/"+filepath.ToSlash(rel)] = b
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	for _, mode := range []string{"light", "dark"} {
		b, err := os.ReadFile(filepath.Join(front, "static", "themes", "cards", id+"-"+mode+".webp"))
		if err != nil {
			return nil, "", err
		}
		files["assets/card-"+mode+".webp"] = b
	}
	z, err := zipFiles(files)
	return z, name, err
}

// zipFiles writes files sorted by name with a fixed time.
func zipFiles(files map[string][]byte) ([]byte, error) {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		method := zip.Deflate
		if strings.HasSuffix(n, ".webp") || strings.HasSuffix(n, ".mp4") || strings.HasSuffix(n, ".theme") {
			method = zip.Store // already packed
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: method, Modified: fixedTime})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[n]); err != nil {
			return nil, err
		}
	}
	err := zw.Close()
	return buf.Bytes(), err
}

func loadKey(path string, create bool) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && create {
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(seed)+"\n"), 0o600); err != nil {
			return nil, err
		}
		fmt.Println("made a throwaway test key:", path)
		return ed25519.NewKeyFromSeed(seed), nil
	}
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("the key file is not a base64 ed25519 seed")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
