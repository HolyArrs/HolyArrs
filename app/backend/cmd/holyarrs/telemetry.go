package main

import (
	"context"
	"log"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/startup"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/telemetry"
)

// startTelemetry turns on OTLP traces and metrics when HOLYARRS_FLAGS has
// "otel" (fork only). The returned function flushes what is left on exit.
func startTelemetry() func() {
	shutdown := telemetry.Start(context.Background(), startup.FeatureOn(startup.OTel), startup.FeatureOn(startup.OTelSensitive), version)
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := shutdown(ctx); err != nil {
			log.Printf("telemetry: last send failed: %v", err)
		}
	}
}
