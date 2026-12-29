package sources

import (
	"errors"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/sources/cards"
)

// A key typed for another site never goes to one that asks for none.
func TestNamedSiteThatAsksForNoKeyStoresNone(t *testing.T) {
	for _, uses := range []string{"torznab", "newznab"} {
		card, err := cards.Parse([]byte(`{"format":2,"uses":"` + uses + `","id":"open-one","name":"Open","about":"x","languages":["en"],"kinds":["tv"],"private":false,"addresses":["https://open.test"],"sign_in":{"type":"none"},"pacing":{"gap_ms":500,"per_hour":1,"timeout_ms":5000},"maintainers":["t"]}`))
		if err != nil {
			t.Fatal(err)
		}
		restore := cards.UseForTest(map[string]*cards.Card{card.ID: card})
		var src domain.Source
		key, _, err := fill(Input{Name: "Open", Format: "site", Site: card.ID, APIKey: "another-sites-key"}, &src, true)
		restore()
		if err != nil || key != "" {
			t.Errorf("%s: key %q, %v", uses, key, err)
		}
	}
}

// A new key for a saved rss site is never dropped without a word when its
// card no longer says where the key goes.
func TestNewKeyWhenTheCardIsNoFeedNow(t *testing.T) {
	was := namedCard(t, "rss", `,"feed":"/feed.xml?pass={key}"`)
	restore := cards.UseForTest(map[string]*cards.Card{was.ID: was})
	var src domain.Source
	if _, _, err := fill(Input{Name: "x", Format: "site", Site: was.ID, APIKey: "k"}, &src, true); err != nil {
		t.Fatal(err)
	}
	restore()
	now := namedCard(t, "torznab", "")
	defer cards.UseForTest(map[string]*cards.Card{was.ID: now})()
	if key, _, err := fill(Input{Name: "x", Format: "rss", APIKey: "new"}, &src, false); !errors.Is(err, ErrFeedKey) {
		t.Fatalf("key %q, %v", key, err)
	}
}

// Sending the add form's body again as a change is refused, not saved as a
// Source nothing can read.
func TestChangeToANamedSiteIsRefused(t *testing.T) {
	for _, uses := range []string{"torznab", "newznab", "unit3d"} {
		card := namedCard(t, uses, "")
		restore := cards.UseForTest(map[string]*cards.Card{card.ID: card})
		var src domain.Source
		in := Input{Name: "x", Format: "site", Site: card.ID, APIKey: "k"}
		if _, _, err := fill(in, &src, true); err != nil {
			t.Fatal(err)
		}
		if _, _, err := fill(in, &src, false); !errors.Is(err, ErrSite) {
			t.Errorf("%s: %v, saved as %s %v", uses, err, src.Format, src.Extra)
		}
		restore()
	}
}
