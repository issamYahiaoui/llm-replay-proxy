package cli

import (
	"context"
	"log/slog"
	"strings"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
)

// telemetry is an optional trace and metric backend for serve.
type telemetry struct {
	port     application.Telemetry // nil when off
	wrapLog  func(slog.Handler) slog.Handler
	shutdown func(context.Context) error
}

func telemetryOff() telemetry {
	return telemetry{
		wrapLog:  func(h slog.Handler) slog.Handler { return h },
		shutdown: func(context.Context) error { return nil },
	}
}

// otlpRequested reports whether the standard OpenTelemetry environment asks
// for export: an OTLP endpoint is set and the SDK is not disabled.
func otlpRequested(getenv func(string) string) bool {
	if strings.EqualFold(strings.TrimSpace(getenv("OTEL_SDK_DISABLED")), "true") {
		return false
	}
	return getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" || getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != ""
}
