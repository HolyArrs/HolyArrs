package webserver

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// TagFor hashes parts into a quoted ETag. Length-prefixing prevents boundary
// collisions between adjacent parts.
func TagFor(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		_, _ = h.Write([]byte(strconv.Itoa(len(p))))
		_, _ = h.Write([]byte{':'})
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{'\n'})
	}
	sum := h.Sum(nil)
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

func tagMatches(inm, tag string) bool {
	if inm == "" || tag == "" {
		return false
	}
	for _, t := range strings.Split(inm, ",") {
		if t = strings.TrimSpace(t); t == tag || t == "*" || strings.TrimPrefix(t, "W/") == tag {
			return true
		}
	}
	return false
}

// NotModified writes ETag, default Cache-Control, and 304 Not Modified when
// If-None-Match matches tag so callers can skip building expensive responses.
// When it returns false it leaves headers untouched so error paths do not emit
// a bogus ETag.
func NotModified(w http.ResponseWriter, r *http.Request, tag string) bool {
	if !tagMatches(r.Header.Get("If-None-Match"), tag) {
		return false
	}
	h := w.Header()
	h.Set("ETag", tag)
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "private, no-cache")
	}
	w.WriteHeader(http.StatusNotModified)
	return true
}

// WriteJSONWithTag writes v with a precomputed ETag without buffering and
// hashing the serialized body a second time.
func WriteJSONWithTag(w http.ResponseWriter, r *http.Request, tag string, v any) {
	if NotModified(w, r, tag) {
		return
	}
	h := w.Header()
	if tag != "" {
		h.Set("ETag", tag)
	}
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "private, no-cache")
	}
	h.Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteTaggedJSON writes v with an ETag (a hash of the body) and, unless
// the handler set its own, "private, no-cache", so the browser keeps the
// answer and revalidates it; a matching If-None-Match gets 304.
func WriteTaggedJSON(w http.ResponseWriter, r *http.Request, v any) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		Internal(w, "webserver", err)
		return
	}
	sum := sha256.Sum256(buf.Bytes())
	tag := `"` + hex.EncodeToString(sum[:12]) + `"`
	if NotModified(w, r, tag) {
		return
	}
	h := w.Header()
	h.Set("ETag", tag)
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "private, no-cache")
	}
	h.Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
