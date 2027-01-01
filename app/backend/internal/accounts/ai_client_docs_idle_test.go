package accounts

import (
	"net/http"
	"testing"
)

func TestAiCIMDFetcherReusesClientWithIdleTimeout(t *testing.T) {
	var c aiCIMD
	first := c.fetcher()
	second := c.fetcher()
	if first == nil {
		t.Fatal("expected non-nil client")
	}
	if first != second {
		t.Fatal("expected aiCIMD.fetcher to reuse one shared *http.Client")
	}
	tr, ok := first.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", first.Transport)
	}
	if tr.IdleConnTimeout <= 0 {
		t.Fatalf("expected positive IdleConnTimeout, got %v", tr.IdleConnTimeout)
	}
}
