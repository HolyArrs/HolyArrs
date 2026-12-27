package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
)

// wentBack writes what the launcher leaves after it left a version on its own.
func wentBack(t *testing.T, dir string, chosen bool) {
	t.Helper()
	app := filepath.Join(dir, "app")
	if err := os.MkdirAll(app, 0o750); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"source": "image", "left": "9.9.9", "chosen": chosen, "rollback_at": time.Now().Add(time.Minute)})
	if err := os.WriteFile(filepath.Join(app, "status.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func noHold() func() { return func() {} }

// The newer version never ran well: the data from before the update goes
// back by itself and the newer data stays in backups.
func TestPutBackUnrun(t *testing.T) {
	dir, err := oldThenNew(t, "CREATE TABLE future(x);")
	if err != nil {
		t.Fatal(err)
	}
	wentBack(t, dir, false)
	_, refused := database.Open(dir, database.Options{})
	var nd *database.NewerDataError
	if !errors.As(refused, &nd) {
		t.Fatalf("got %v", refused)
	}
	if !putBackUnrun(dir, refused, noHold) {
		t.Fatal("not put back")
	}
	if v, err := openVersion(t, dir); err != nil || v != nd.Know {
		t.Fatalf("version %d, %v", v, err)
	}
	if kept, _ := filepath.Glob(filepath.Join(dir, "backups", "before-restore-*", database.MainFile)); len(kept) != 1 {
		t.Fatalf("kept %v", kept)
	}
}

// Anything that shows the newer version ran, or a person chose, leaves the
// data alone, so the page asks.
func TestPutBackUnrunLeavesItAlone(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, dir string){
		"no going back": func(*testing.T, string) {},
		"owner chose":   func(t *testing.T, dir string) { wentBack(t, dir, true) },
		"began its work": func(t *testing.T, dir string) {
			wentBack(t, dir, false)
			b, _ := json.Marshal(map[string]any{"version": "9.9.9", "at": time.Now()})
			if err := os.WriteFile(filepath.Join(dir, "app", "began.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"no backup": func(t *testing.T, dir string) {
			wentBack(t, dir, false)
			if err := os.RemoveAll(filepath.Join(dir, "backups")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := oldThenNew(t, "CREATE TABLE future(x);")
			if err != nil {
				t.Fatal(err)
			}
			set(t, dir)
			_, refused := database.Open(dir, database.Options{})
			if putBackUnrun(dir, refused, noHold) {
				t.Fatal("put back")
			}
			if _, err := database.Open(dir, database.Options{}); err == nil {
				t.Fatal("data changed")
			}
		})
	}
}

// The app itself opens on the old data, with no code page.
func TestOlderVersionOpensByItself(t *testing.T) {
	dir, err := oldThenNew(t, "CREATE TABLE future(x);")
	if err != nil {
		t.Fatal(err)
	}
	wentBack(t, dir, false)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	_ = l.Close()
	c, err := parseFlags([]string{"-config", dir, "-addr", addr}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, c, runOpts{}) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(2 * time.Minute); ; {
		resp, err := http.Get("http://" + addr + "/readyz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("never ready: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
