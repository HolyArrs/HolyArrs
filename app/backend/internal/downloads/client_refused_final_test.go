package downloads

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQbit415IsReleaseRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/add":
			w.WriteHeader(http.StatusUnsupportedMediaType)
			_, _ = w.Write([]byte("Unsupported Media Type"))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer srv.Close()

	_, err := NewQbittorrent(srv.URL, nil).Add(context.Background(), AddRequest{
		URL:      "http://fake-indexer/bad.torrent",
		InfoHash: hash,
	})
	var rr releaseRefused
	if !errors.As(err, &rr) {
		t.Fatalf("want releaseRefused on HTTP 415, got %v", err)
	}
}

func TestSabnzbdRefusalIsReleaseRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  AddRequest
		body string
	}{
		{"addfile status false", AddRequest{File: []byte("<nzb/>"), Name: "bad"}, `{"status":false}`},
		{"addurl status false", AddRequest{URL: "http://fake-indexer/bad.nzb"}, `{"status":false}`},
		{"addurl empty nzo_ids", AddRequest{URL: "http://fake-indexer/bad.nzb"}, `{"status":true,"nzo_ids":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("mode") {
				case "queue":
					_, _ = w.Write([]byte(`{"queue":{"slots":[]}}`))
				case "history":
					_, _ = w.Write([]byte(`{"history":{"slots":[]}}`))
				case "warnings":
					_, _ = w.Write([]byte(`{"warnings":[]}`))
				default:
					_, _ = w.Write([]byte(tc.body))
				}
			}))
			defer srv.Close()

			_, err := NewSabnzbd(srv.URL, "key", nil).Add(context.Background(), tc.req)
			var rr releaseRefused
			if !errors.As(err, &rr) {
				t.Fatalf("want releaseRefused, got %v", err)
			}
		})
	}
}
