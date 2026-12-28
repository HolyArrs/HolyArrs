package hooks

import (
	"crypto/rand"
	"sync"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/webserver"
)

// streamLife is how long a media stream link works.
const streamLife = 10 * time.Minute

// pageWake is how long past its end a page link can still be renewed: the
// app's page renews it while open, but a sleeping phone or computer can't.
const pageWake = 24 * time.Hour

// pageLinks is how many page links are kept for one person.
const pageLinks = 32

type stream struct {
	plugin, ref string // ref: a file id for media, a page id for pages
	until       time.Time
	// person is the only one a media link plays for, 0 being anyone signed in;
	// for a page it is who opened it, the only one who may renew it.
	person int64
	// viewer is who opened a page, read again for each of its files.
	viewer func() (webserver.Caller, bool)
}

// streams are the signed, short-lived media links handed to plugins. A link
// names a file by a random token, never by its path.
type streams struct {
	mu  sync.Mutex
	m   map[string]stream
	now func() time.Time
	// wake is how long an ended link is kept so it can be renewed.
	wake time.Duration
}

func newStreams() *streams { return &streams{m: map[string]stream{}, now: time.Now} }

func (s *streams) issue(plugin, ref string) (string, time.Time) {
	return s.add(stream{plugin: plugin, ref: ref})
}

func (s *streams) add(v stream) (string, time.Time) {
	tok := "hms_" + rand.Text()
	v.until = s.now().Add(streamLife)
	s.mu.Lock()
	defer s.mu.Unlock()
	mine, oldest := 0, ""
	for k, old := range s.m {
		switch {
		case s.gone(old):
			delete(s.m, k)
		case s.wake > 0 && old.person == v.person:
			mine++
			if oldest == "" || old.until.Before(s.m[oldest].until) {
				oldest = k
			}
		}
	}
	if mine >= pageLinks {
		delete(s.m, oldest)
	}
	s.m[tok] = v
	return tok, v.until
}

// open is what a live token names.
func (s *streams) open(tok string) (stream, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.kept(tok)
	if !ok || s.now().After(v.until) {
		return stream{}, false
	}
	return v, true
}

// ended is what a link still kept names, live or not: enough to say whether
// it may be renewed, never to load anything.
func (s *streams) ended(tok string) (stream, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kept(tok)
}

// renew gives a kept link its full life again.
func (s *streams) renew(tok string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.kept(tok)
	if !ok {
		return time.Time{}, false
	}
	v.until = s.now().Add(streamLife)
	s.m[tok] = v
	return v.until, true
}

// kept is tok's entry, forgetting one past saving. s.mu is held.
func (s *streams) kept(tok string) (stream, bool) {
	v, ok := s.m[tok]
	if ok && s.gone(v) {
		delete(s.m, tok)
		ok = false
	}
	return v, ok
}

func (s *streams) gone(v stream) bool { return s.now().After(v.until.Add(s.wake)) }

// drop ends every link of plugin.
func (s *streams) drop(plugin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.m {
		if v.plugin == plugin {
			delete(s.m, k)
		}
	}
}
