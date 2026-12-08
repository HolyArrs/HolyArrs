package telemetry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// record turns the hooks on with in-memory providers for one test.
func record(t *testing.T) (*tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
	sr := tracetest.NewSpanRecorder()
	mr := sdkmetric.NewManualReader()
	use(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)), sdkmetric.NewMeterProvider(sdkmetric.WithReader(mr)))
	t.Cleanup(func() { on.Store(false); sensitive.Store(false) })
	return sr, mr
}

func TestHTTPClient_RecordsSensitiveOnlyWhenEnabled(t *testing.T) {
	sr, _ := record(t)
	sensitive.Store(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Response-Secret", "response-value")
		_, _ = w.Write([]byte("response-body"))
	}))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/secret-path?token=url-secret", strings.NewReader("request-secret"))
	req.Header.Set("Authorization", "header-secret")
	resp, err := HTTPClient(srv.Client()).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("got %d spans", len(spans))
	}
	for _, a := range spans[0].Attributes() {
		if strings.Contains(a.Value.Emit(), "secret") || strings.Contains(a.Value.Emit(), "response-body") {
			t.Fatalf("sensitive data recorded by default: %s=%s", a.Key, a.Value.Emit())
		}
	}
	sensitive.Store(true)
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/secret-path?token=url-secret", strings.NewReader("request-secret"))
	req.Header.Set("Authorization", "header-secret")
	resp, err = HTTPClient(srv.Client()).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	spans = sr.Ended()
	if len(spans) != 2 {
		t.Fatalf("got %d spans", len(spans))
	}
	var foundURL, foundHeader, foundRequestBody, foundResponseBody bool
	for _, a := range spans[1].Attributes() {
		v := a.Value.Emit()
		foundURL = foundURL || strings.Contains(v, "url-secret")
		foundHeader = foundHeader || strings.Contains(v, "header-secret")
		foundRequestBody = foundRequestBody || strings.Contains(v, "request-secret")
		foundResponseBody = foundResponseBody || strings.Contains(v, "response-body")
	}
	if !foundURL || !foundHeader || !foundRequestBody || !foundResponseBody {
		t.Fatalf("sensitive mode omitted data: url=%t header=%t request=%t response=%t", foundURL, foundHeader, foundRequestBody, foundResponseBody)
	}
}

func TestStart_OffDoesNothing(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	if err := Start(context.Background(), false, false, "1.0.0")(context.Background()); err != nil || on.Load() {
		t.Fatalf("off: err %v, on %t", err, on.Load())
	}
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	if Start(context.Background(), true, false, "1.0.0"); on.Load() {
		t.Fatal("on without an endpoint")
	}
	called := false
	Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	if !called {
		t.Fatal("off handler did not pass the request on")
	}
}

func TestHandler_SpanCarriesPatternNotURL(t *testing.T) {
	sr, mr := record(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/library/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush() // handlers type-assert Flusher; the wrapper must keep it
		w.WriteHeader(http.StatusTeapot)
	})
	h := Handler(mux)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/library/7?apikey=s3cret", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/nowhere/secret-path", nil))

	spans := sr.Ended()
	if len(spans) != 2 {
		t.Fatalf("%d spans", len(spans))
	}
	if n := spans[0].Name(); n != "GET /api/v1/library/{id}" {
		t.Errorf("name %q", n)
	}
	if n := spans[1].Name(); n != "GET unmatched" {
		t.Errorf("unmatched name %q", n)
	}
	for _, s := range spans {
		for _, a := range s.Attributes() {
			v := a.Value.Emit()
			if strings.Contains(v, "s3cret") || strings.Contains(v, "apikey") || strings.Contains(v, "/library/7") || strings.Contains(v, "secret-path") {
				t.Errorf("%s leaks %s=%s", s.Name(), a.Key, v)
			}
		}
	}
	if !hasAttr(spans[0].Attributes(), "http.response.status_code", "418") {
		t.Errorf("status not recorded: %v", spans[0].Attributes())
	}
	if !hasMetric(t, mr, "http.server.request.duration") {
		t.Error("no request duration metric")
	}
}

func TestJobSpan_OutcomeOnly(t *testing.T) {
	sr, mr := record(t)
	_, end := JobSpan(context.Background(), "search_slot", 42, 2)
	end("failed")
	spans := sr.Ended()
	if len(spans) != 1 || spans[0].Name() != "job search_slot" {
		t.Fatalf("spans %v", spans)
	}
	a := spans[0].Attributes()
	if !hasAttr(a, "holyarrs.job.outcome", "failed") || !hasAttr(a, "holyarrs.job.id", "42") || !hasAttr(a, "holyarrs.job.attempt", "2") {
		t.Errorf("attributes %v", a)
	}
	if !hasMetric(t, mr, "holyarrs.job.runs") || !hasMetric(t, mr, "holyarrs.job.duration") {
		t.Error("job metrics missing")
	}
}

func hasAttr(as []attribute.KeyValue, key, want string) bool {
	for _, a := range as {
		if string(a.Key) == key && a.Value.Emit() == want {
			return true
		}
	}
	return false
}

func hasMetric(t *testing.T, mr *sdkmetric.ManualReader, name string) bool {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := mr.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return true
			}
		}
	}
	return false
}
