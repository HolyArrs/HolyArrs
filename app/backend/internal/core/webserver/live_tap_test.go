package webserver

import (
	"encoding/json"
	"runtime"
	"testing"
	"time"
)

func TestLiveHubTapExitsOnClose(t *testing.T) {
	hub := NewLiveHub(LiveOptions{})
	before := runtime.NumGoroutine()
	got := make(chan string, 1)
	hub.Tap(func(topic string, _ json.RawMessage) {
		select {
		case got <- topic:
		default:
		}
	})
	hub.Publish("ping", map[string]string{"ok": "yes"})
	select {
	case topic := <-got:
		if topic != "ping" {
			t.Fatalf("got topic %q, want ping", topic)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tapped event")
	}

	hub.Close()
	// Publishing after Close must not panic on a closed tap channel.
	hub.Publish("after", map[string]string{"ok": "no"})

	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if g := runtime.NumGoroutine(); g > before {
		t.Fatalf("expected tap goroutine to exit after Close (before=%d, after=%d)", before, g)
	}
}
