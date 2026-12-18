package plugins_test

import (
	"context"
	"testing"
)

// Theme packs are fetched as .holytheme from PackURL first; .theme below
// the list address is the fallback.

func TestThemePackHolythemeFirst(t *testing.T) {
	ts, pk := newThemeServer(t), newThemeServer(t)
	pack := oceanPack(t)
	ts.publish(t, 1, map[string][]byte{"ocean@1.0.0": pack})
	ts.set("themes/ocean-1.0.0.theme", []byte("old address must not be used"))
	pk.set("themes/ocean-1.0.0.holytheme", pack)
	p := ts.packs(t)
	p.PackURL = pk.srv.URL + "/"
	if err := p.Install(context.Background(), "ocean"); err != nil {
		t.Fatal(err)
	}
}

func TestThemePackHolythemeDownFallsBack(t *testing.T) {
	ts, pk := newThemeServer(t), newThemeServer(t)
	ts.publish(t, 1, map[string][]byte{"ocean@1.0.0": oceanPack(t)})
	p := ts.packs(t)
	p.PackURL = pk.srv.URL + "/"
	pk.srv.Close()
	if err := p.Install(context.Background(), "ocean"); err != nil {
		t.Fatal(err)
	}
}

func TestThemePackHolythemeBadFallsBack(t *testing.T) {
	ts, pk := newThemeServer(t), newThemeServer(t)
	ts.publish(t, 1, map[string][]byte{"ocean@1.0.0": oceanPack(t)})
	pk.set("themes/ocean-1.0.0.holytheme", []byte("not the pack"))
	p := ts.packs(t)
	p.PackURL = pk.srv.URL + "/"
	if err := p.Install(context.Background(), "ocean"); err != nil {
		t.Fatal(err)
	}
}
