//go:build otel

package cli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/adapters/otlp"
)

// startTelemetry in the otel build: export over OTLP when an endpoint is set.
func startTelemetry(ctx context.Context, cfg Config, getenv func(string) string, log *slog.Logger) (telemetry, error) {
	if !otlpRequested(getenv) {
		return telemetryOff(), nil
	}
	exp, err := otlp.New(ctx, otlp.Options{ServiceVersion: Version, Upstream: cfg.Upstream})
	if err != nil {
		return telemetry{}, fmt.Errorf("start OpenTelemetry: %w", err)
	}
	log.Info("OpenTelemetry export on", "semconv", otlp.SemconvVersion)
	return telemetry{port: exp, wrapLog: otlp.LogHandler, shutdown: exp.Shutdown}, nil
}
