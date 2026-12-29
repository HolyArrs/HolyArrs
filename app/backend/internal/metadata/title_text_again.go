package metadata

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Names kept before #3346 may be another country's (French "Divisé" for
// Split), and a released movie's texts are seldom read again by themselves.
// Such a text is still shown at once; its title is then read again in the
// background, one at a time, as a fetch-ahead, and only the first time.

// pickedKey marks kept texts whose names were picked by today's rule.
const pickedKey = "picked"

// severalCountries are the languages TMDB keeps for more than one country,
// the only ones where a name could have been borrowed.
var severalCountries = []string{"ar", "de", "es", "fr", "nl", "pt", "zh"}

const (
	againMax   = 20000            // titles waiting at most
	againPause = 10 * time.Minute // after a failed read, before asking again
)

// oldPick says whether texts' name in lang may be another country's.
func oldPick(texts map[string]TitleText, lang string) bool {
	if _, ok := texts[pickedKey]; ok || textIn(texts, lang).Name == "" {
		return false
	}
	code, _, _ := strings.Cut(lang, "-")
	return slices.Contains(severalCountries, code)
}

// pickAgain queues titles (kind, TMDB id) for a new read. It never waits.
func (t *TMDB) pickAgain(refs ...[2]string) {
	if len(refs) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Now().Before(t.againAfter) {
		return
	}
	if t.againSeen == nil {
		t.againSeen = map[[2]string]bool{}
	}
	for _, ref := range refs {
		if !t.againSeen[ref] && len(t.again) < againMax {
			t.againSeen[ref] = true
			t.again = append(t.again, ref)
		}
	}
	if !t.againOn && len(t.again) > 0 {
		t.againOn = true
		go t.readAgain()
	}
}

// readAgain reads the waiting titles until none is left. The first failure
// (the server is down or asks us to wait) drops the rest: they are queued
// again when they are next shown, after a pause.
func (t *TMDB) readAgain() {
	for {
		t.mu.Lock()
		if len(t.again) == 0 {
			t.again, t.againOn = nil, false
			t.mu.Unlock()
			return
		}
		ref := t.again[0]
		t.again = t.again[1:]
		t.mu.Unlock()

		ctx, cancel := context.WithTimeout(Ahead(context.Background()), tmdbRefreshWait)
		var err error
		if ref[0] == "show" {
			_, err = t.ShowSummary(ctx, "tmdb:"+ref[1])
		} else {
			_, err = t.Movie(ctx, "tmdb:"+ref[1])
		}
		cancel()
		if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrShowNotFound) {
			t.mu.Lock()
			t.again, t.againSeen, t.againOn = nil, nil, false
			t.againAfter = time.Now().Add(againPause)
			t.mu.Unlock()
			return
		}
		if err == nil { // the kept texts are marked now; a title that is gone is not asked again
			t.mu.Lock()
			delete(t.againSeen, ref)
			t.mu.Unlock()
		}
	}
}
