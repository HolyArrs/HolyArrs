package discover

import (
	"net/http/httptest"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// Home and Calendar cards show Library names in the person's language; the
// user's own name, an artist and English stay as stored.
func TestLocalNamesForHomeAndCalendar(t *testing.T) {
	s := homeStore(t)
	f := homeFixture{t, s}
	m, _ := f.title("movie", "Seven")
	own, _ := f.title("movie", "My Own")
	art, _ := f.title("artist", "Band")
	f.exec(`UPDATE titles SET source_ids = json_object('tmdb', CAST(id AS TEXT)) WHERE id IN (?, ?)`, m.ID, own.ID)
	f.exec(`UPDATE titles SET custom_name = 'My Own' WHERE id = ?`, own.ID)
	h := testHandlers(s, &batchSpanishText{spanishText: spanishText{metadata.Lab()}})
	r := httptest.NewRequest("GET", "/api/v1/home", nil)
	r.Header.Set("X-HolyArrs-Language", "es")
	cards := []HomeCard{{Kind: "movie", TitleID: m.ID, Name: "Seven"}, {Kind: "movie", TitleID: own.ID, Name: "My Own"}, {Kind: "artist", TitleID: art.ID, Name: "Band"}}
	h.homeNames(r, cards)
	if cards[0].Name == "Seven" || cards[1].Name != "My Own" || cards[2].Name != "Band" {
		t.Fatalf("es names: %+v", cards)
	}
	en := []HomeCard{{Kind: "movie", TitleID: m.ID, Name: "Seven"}}
	h.homeNames(httptest.NewRequest("GET", "/api/v1/home", nil), en)
	if en[0].Name != "Seven" {
		t.Fatalf("English changed: %q", en[0].Name)
	}
}
