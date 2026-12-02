//go:build !otel

package cli

import (
	"context"
	"log/slog"
)

// startTelemetry in the default build: there is no exporter, so a requested
// OTLP endpoint only produces a warning.
func startTelemetry(_ context.Context, _ Config, getenv func(string) string, log *slog.Logger) (telemetry, error) {
	if otlpRequested(getenv) {
		log.Warn("OTEL_EXPORTER_OTLP_ENDPOINT is set but this binary was built without OpenTelemetry; build with -tags otel or use the otel image")
	}
	return telemetryOff(), nil
}
