package sources

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// A card that reads a free mark says so in the site list, so the form can offer Freeleech only.
func TestCardSiteSaysItMarksFreeleech(t *testing.T) {
	card := func(format, free string) *cards.Card {
		c, err := cards.Parse([]byte(`{"format":` + format + `,"id":"free-one","name":"Free","about":"x","languages":["en"],"kinds":["movie"],"private":true,"addresses":["https://free.test"],"sign_in":{"type":"cookie"},"pacing":{"gap_ms":5000,"per_hour":60,"timeout_ms":5000},"maintainers":["t"],
			"search":{"path":"/s?q={text}","headers":{"Cookie":"{cookie}"}},"reader":{"type":"json","items":"rows","fields":{"title":"name","link":"/d/{id}"` + free + `}},"categories":{"movie":["1"]}}`))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, x := range []struct {
		format, free string
		want         bool
	}{{"2", `,"free":"free"`, true}, {"1", "", false}, {"2", "", false}} {
		site, ok := cardSite(card(x.format, x.free))
		if !ok || site.Freeleech != x.want {
			t.Errorf("format %s free %q: ok %v freeleech %v, want %v", x.format, x.free, ok, site.Freeleech, x.want)
		}
	}
}
