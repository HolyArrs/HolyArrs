// Package telemetry sends traces and metrics over OTLP/HTTP when the held-back
// switch "otel" is on and an OTLP endpoint is set (the standard OTEL_*
// variables). Off, every hook here passes straight through.
//
// By default, spans and metrics skip log secret masking and carry only an
// allowlist: method, route pattern, status, job kind, id, attempt and outcome.
// The separate sensitive switch opts outbound spans into URLs, headers and bodies.
package telemetry

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/outbound"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Switch is the HOLYARRS_FLAGS name that turns telemetry on.
const Switch = "otel"

const scope = "github.com/HolyArrs/holyarrs"

// DatabaseRole reports whether an SQLite connection belongs to a read or write pool.
func DatabaseRole(readOnly bool) attribute.KeyValue {
	role := "write"
	if readOnly {
		role = "read"
	}
	return attribute.String("db.namespace", role)
}

// on is read by every hook; false keeps them free.
var on atomic.Bool
var sensitive atomic.Bool

var (
	tracer      trace.Tracer                  = otel.Tracer(scope)
	propagator  propagation.TextMapPropagator = propagation.TraceContext{}
	reqDuration metric.Float64Histogram
	jobDuration metric.Float64Histogram
	jobRuns     metric.Int64Counter
)

// Start turns telemetry on when enabled is true and an OTLP endpoint is set.
// It returns the function that flushes and stops it; when off that does nothing.
func Start(ctx context.Context, enabled, allowSensitive bool, version string) func(context.Context) error {
	none := func(context.Context) error { return nil }
	if !enabled {
		sensitive.Store(false)
		return none
	}
	sensitive.Store(allowSensitive)
	// Traces and metrics may go to different places (Tempo and Prometheus), each with its own variable.
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" && os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") == "" {
		log.Printf("telemetry: %s is on but OTEL_EXPORTER_OTLP_ENDPOINT is not set; nothing is sent", Switch)
		return none
	}
	// Defaults first: OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES win (last value wins).
	res, err := resource.New(ctx,
		resource.WithAttributes(attribute.String("service.name", "holyarrs"), attribute.String("service.version", version)),
		resource.WithFromEnv())
	if err != nil {
		log.Printf("telemetry: resource: %v", err)
	}
	client := exportClient()
	te, err := otlptracehttp.New(ctx, otlptracehttp.WithHTTPClient(client))
	if err != nil {
		log.Printf("telemetry: off, the trace exporter failed: %v", err)
		return none
	}
	me, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithHTTPClient(client))
	if err != nil {
		log.Printf("telemetry: off, the metric exporter failed: %v", err)
		return none
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(te), sdktrace.WithResource(res))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(me)), sdkmetric.WithResource(res))
	if err := runtime.Start(runtime.WithMeterProvider(mp)); err != nil {
		log.Printf("telemetry: runtime metrics: %v", err)
	}
	use(tp, mp)
	log.Printf("telemetry: sending traces and metrics over OTLP/HTTP")
	return func(ctx context.Context) error {
		on.Store(false)
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}
}

// use points the hooks at the given providers and turns them on. Tests call
// it with in-memory providers.
func use(tp trace.TracerProvider, mp metric.MeterProvider) {
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagator)
	tracer = tp.Tracer(scope)
	m := mp.Meter(scope)
	reqDuration, _ = m.Float64Histogram("http.server.request.duration", metric.WithUnit("s"), metric.WithDescription("Duration of HTTP server requests."))
	jobDuration, _ = m.Float64Histogram("holyarrs.job.duration", metric.WithUnit("s"), metric.WithDescription("Duration of Job runs."))
	jobRuns, _ = m.Int64Counter("holyarrs.job.runs", metric.WithDescription("Job runs by kind and outcome."))
	on.Store(true)
}

// exportClient dials through the outbound policy and the app proxy, like
// every other outside call; a collector on the local network is allowed.
func exportClient() *http.Client {
	d := outbound.PolicyDialer(outbound.NotMetadata)
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		DialContext:         d.DialContext,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        4,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}}
}
