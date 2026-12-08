package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// HTTPClient returns a copy whose transport creates client spans. It records
// the method and response status; sensitive data is opt-in through its switch.
func HTTPClient(client *http.Client) *http.Client {
	copy := *client
	transport := copy.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	if _, ok := transport.(httpTransport); ok {
		return &copy
	}
	copy.Transport = httpTransport{next: transport}
	return &copy
}

type httpTransport struct{ next http.RoundTripper }

func (t httpTransport) CloseIdleConnections() {
	if c, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (t httpTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !on.Load() {
		return t.next.RoundTrip(r)
	}
	ctx, span := tracer.Start(r.Context(), "HTTP "+r.Method, trace.WithSpanKind(trace.SpanKindClient))
	if sensitive.Load() {
		url := r.URL.String()
		if len(url) > 16<<10 {
			url = url[:16<<10]
		}
		span.SetAttributes(attribute.String("http.url", url))
		span.SetAttributes(headerAttributes("http.request.header.", r.Header)...)
		if r.GetBody != nil {
			if body, err := r.GetBody(); err == nil {
				b, _ := io.ReadAll(io.LimitReader(body, 16<<10))
				_ = body.Close()
				span.SetAttributes(attribute.String("http.request.body", string(b)))
			}
		}
	}
	resp, err := t.next.RoundTrip(r.WithContext(ctx))
	attrs := []attribute.KeyValue{attribute.String("http.request.method", r.Method)}
	if resp != nil {
		attrs = append(attrs, attribute.Int("http.response.status_code", resp.StatusCode))
		if sensitive.Load() {
			attrs = append(attrs, headerAttributes("http.response.header.", resp.Header)...)
		}
	}
	span.SetAttributes(attrs...)
	if err != nil {
		span.SetStatus(codes.Error, "HTTP request failed")
	}
	if resp != nil && resp.Body != nil {
		resp.Body = &tracedBody{ReadCloser: resp.Body, span: span, sensitive: sensitive.Load()}
	} else {
		span.End()
	}
	return resp, err
}

func headerAttributes(prefix string, headers http.Header) []attribute.KeyValue {
	const limit = 16 << 10
	var attrs []attribute.KeyValue
	used := 0
	for name, values := range headers {
		values = append([]string(nil), values...)
		for i := range values {
			remaining := limit - used
			if remaining <= 0 {
				return attrs
			}
			if len(values[i]) > remaining {
				values[i] = values[i][:remaining]
			}
			used += len(values[i])
		}
		attrs = append(attrs, attribute.StringSlice(prefix+strings.ToLower(name), values))
	}
	return attrs
}

type tracedBody struct {
	io.ReadCloser
	span      trace.Span
	sensitive bool
	buf       bytes.Buffer
}

func (b *tracedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if b.sensitive && b.buf.Len() < 16<<10 {
		_, _ = b.buf.Write(p[:min(n, (16<<10)-b.buf.Len())])
	}
	if err == io.EOF {
		b.finish()
	}
	return n, err
}

func (b *tracedBody) Close() error {
	err := b.ReadCloser.Close()
	b.finish()
	return err
}

func (b *tracedBody) finish() {
	if b.span == nil {
		return
	}
	if b.sensitive {
		b.span.SetAttributes(attribute.String("http.response.body", b.buf.String()))
	}
	b.span.End()
	b.span = nil
}

// Handler gives each request a server span named by its mux pattern. Put it
// right outside the mux, as webserver.RecordRouteHits: the mux writes the
// matched pattern into the request. The raw path and query never go in.
func Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !on.Load() {
			next.ServeHTTP(w, r)
			return
		}
		began := time.Now()
		ctx := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(ctx, r.Method, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		sw := &statusWriter{ResponseWriter: w}
		r = r.WithContext(ctx)
		next.ServeHTTP(sw, r)
		route := routeOf(r.Pattern)
		code := sw.code
		if code == 0 {
			code = http.StatusOK
		}
		span.SetName(r.Method + " " + route)
		attrs := []attribute.KeyValue{
			attribute.String("http.request.method", r.Method),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", code),
		}
		span.SetAttributes(attrs...)
		if code >= 500 {
			span.SetStatus(codes.Error, http.StatusText(code))
		}
		reqDuration.Record(ctx, time.Since(began).Seconds(), metric.WithAttributes(attrs...))
	})
}

// routeOf drops the method a pattern may start with ("GET /api/v1/x" gives
// "/api/v1/x"). A request no route matched gives "unmatched", never its path.
func routeOf(pattern string) string {
	if pattern == "" {
		return "unmatched"
	}
	if i := strings.IndexByte(pattern, ' '); i >= 0 {
		return pattern[i+1:]
	}
	return pattern
}

// JobSpan starts the span of one Job run. Call end with the outcome code
// ("ok", "failed", ...); the error text is left out, as it may hold a path or
// a secret.
func JobSpan(ctx context.Context, kind string, id int64, attempt int) (context.Context, func(outcome string)) {
	if !on.Load() {
		return ctx, func(string) {}
	}
	began := time.Now()
	ctx, span := tracer.Start(ctx, "job "+kind, trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(
		attribute.String("holyarrs.job.kind", kind),
		attribute.Int64("holyarrs.job.id", id),
		attribute.Int("holyarrs.job.attempt", attempt)))
	return ctx, func(outcome string) {
		span.SetAttributes(attribute.String("holyarrs.job.outcome", outcome))
		if outcome != "ok" && outcome != "cancelled" {
			span.SetStatus(codes.Error, outcome)
		}
		span.End()
		attrs := metric.WithAttributes(attribute.String("holyarrs.job.kind", kind), attribute.String("holyarrs.job.outcome", outcome))
		jobDuration.Record(ctx, time.Since(began).Seconds(), attrs)
		jobRuns.Add(ctx, 1, attrs)
	}
}

// statusWriter remembers the status and keeps Flush and Hijack working for
// handlers that type-assert them (backups, controls, gzip).
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.code == 0 {
		s.code = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.code == 0 {
		s.WriteHeader(http.StatusOK)
	}
	n, err := s.ResponseWriter.Write(b)
	return n, err
}

// ReadFrom keeps io.Copy's optimized path for large responses such as backups.
func (s *statusWriter) ReadFrom(r io.Reader) (int64, error) {
	if s.code == 0 {
		s.code = http.StatusOK
	}
	return io.Copy(s.ResponseWriter, r)
}

func (s *statusWriter) Flush() { _ = http.NewResponseController(s.ResponseWriter).Flush() }

func (s *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(s.ResponseWriter).Hijack()
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
