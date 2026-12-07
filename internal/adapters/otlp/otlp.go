//go:build otel

// Package otlp implements the Telemetry port with the OpenTelemetry Go SDK:
// one CLIENT span per proxied call and the GenAI client metrics, exported
// over OTLP/HTTP. It is compiled only with the otel build tag, so the default
// binary links no third-party module (ADR 0006).
//
// Attribute and metric names follow open-telemetry/semantic-conventions-genai
// v0.1.0. Prompts and completions are never recorded.
package otlp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/application"
)

// SemconvVersion is the pinned release of the GenAI semantic conventions.
const SemconvVersion = "open-telemetry/semantic-conventions-genai v0.1.0"

const scopeName = "github.com/issamYahiaoui/llm-replay-proxy"

// Attribute keys from the pinned conventions, plus Tape's own tape.* keys.
const (
	attrOperation     = attribute.Key("gen_ai.operation.name")
	attrProvider      = attribute.Key("gen_ai.provider.name")
	attrRequestModel  = attribute.Key("gen_ai.request.model")
	attrRequestStream = attribute.Key("gen_ai.request.stream")
	attrResponseID    = attribute.Key("gen_ai.response.id")
	attrResponseModel = attribute.Key("gen_ai.response.model")
	attrFinishReasons = attribute.Key("gen_ai.response.finish_reasons")
	attrTTFC          = attribute.Key("gen_ai.response.time_to_first_chunk")
	attrInputTokens   = attribute.Key("gen_ai.usage.input_tokens")
	attrOutputTokens  = attribute.Key("gen_ai.usage.output_tokens")
	attrCacheRead     = attribute.Key("gen_ai.usage.cache_read.input_tokens")
	attrCacheWrite    = attribute.Key("gen_ai.usage.cache_write.input_tokens")
	attrErrorType     = attribute.Key("error.type")
	attrServerAddress = attribute.Key("server.address")
	attrServerPort    = attribute.Key("server.port")
	attrHTTPStatus    = attribute.Key("http.response.status_code")
	attrTapeMode      = attribute.Key("tape.mode")
	attrTapeName      = attribute.Key("tape.name")
)

// Bucket boundaries the conventions advise for the duration histograms.
var secondsBuckets = []float64{0.01, 0.02, 0.04, 0.08, 0.16, 0.32, 0.64, 1.28, 2.56, 5.12, 10.24, 20.48, 40.96, 81.92}

// Options configures the exporter. The OTLP endpoint, headers and export
// interval come from the standard OTEL_* environment variables.
type Options struct {
	ServiceVersion string
	// Upstream is the provider base URL; it sets server.address and server.port.
	Upstream string
}

// Exporter is the Telemetry port backed by the OpenTelemetry SDK.
type Exporter struct {
	tp      *sdktrace.TracerProvider
	mp      *sdkmetric.MeterProvider
	tracer  trace.Tracer
	server  []attribute.KeyValue
	metrics instruments
}

type instruments struct {
	duration, ttfc                    metric.Float64Histogram
	input, output, cacheRead, cacheWr metric.Int64Counter
}

// New starts the trace and metric pipelines.
func New(ctx context.Context, o Options) (*Exporter, error) {
	res, err := resource.New(ctx,
		resource.WithAttributes(
			attribute.String("service.name", "tape"),
			attribute.String("service.version", o.ServiceVersion),
			// Several proxies (one per test job) must not collide in a backend.
			attribute.String("service.instance.id", instanceID()),
		),
		resource.WithTelemetrySDK(),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, err
	}
	spans, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	points, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return nil, err
	}
	e := &Exporter{
		tp:     sdktrace.NewTracerProvider(sdktrace.WithBatcher(spans), sdktrace.WithResource(res)),
		mp:     sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(points)), sdkmetric.WithResource(res)),
		server: serverAttrs(o.Upstream),
	}
	e.tracer = e.tp.Tracer(scopeName)
	if e.metrics, err = newInstruments(e.mp.Meter(scopeName)); err != nil {
		return nil, errors.Join(err, e.Shutdown(ctx))
	}
	return e, nil
}

func newInstruments(m metric.Meter) (instruments, error) {
	var in instruments
	var errs [6]error
	in.duration, errs[0] = m.Float64Histogram("gen_ai.client.inference.duration",
		metric.WithUnit("s"), metric.WithDescription("GenAI client inference operation duration."),
		metric.WithExplicitBucketBoundaries(secondsBuckets...))
	in.ttfc, errs[1] = m.Float64Histogram("gen_ai.client.inference.time_to_first_chunk",
		metric.WithUnit("s"), metric.WithDescription("Time from the start of a logical inference operation to the first chunk in its streaming response."),
		metric.WithExplicitBucketBoundaries(secondsBuckets...))
	in.input, errs[2] = m.Int64Counter("gen_ai.client.inference.usage.input_tokens",
		metric.WithUnit("{token}"), metric.WithDescription("The number of input (prompt) tokens used, including cached tokens."))
	in.output, errs[3] = m.Int64Counter("gen_ai.client.inference.usage.output_tokens",
		metric.WithUnit("{token}"), metric.WithDescription("The number of output (completion) tokens used, including reasoning tokens."))
	in.cacheRead, errs[4] = m.Int64Counter("gen_ai.client.inference.usage.cache_read.input_tokens",
		metric.WithUnit("{token}"), metric.WithDescription("The number of input tokens served from a provider-managed cache."))
	in.cacheWr, errs[5] = m.Int64Counter("gen_ai.client.inference.usage.cache_write.input_tokens",
		metric.WithUnit("{token}"), metric.WithDescription("The number of input tokens written to a provider-managed cache."))
	return in, errors.Join(errs[:]...)
}

// Shutdown flushes and stops both pipelines.
func (e *Exporter) Shutdown(ctx context.Context) error {
	return errors.Join(e.tp.Shutdown(ctx), e.mp.Shutdown(ctx))
}

// StartCall opens a CLIENT span named "{operation} {model}".
func (e *Exporter) StartCall(ctx context.Context, info application.CallInfo) (context.Context, application.CallSpan) {
	server := e.server
	if info.Upstream != "" {
		server = serverAttrs(info.Upstream)
	}
	base := append([]attribute.KeyValue{
		attrOperation.String(info.Operation),
		attrProvider.String(info.Provider),
		attrTapeMode.String(string(info.Mode)),
	}, server...)
	if info.RequestModel != "" {
		base = append(base, attrRequestModel.String(info.RequestModel))
	}
	startAttrs := base
	if info.Stream {
		startAttrs = append(append([]attribute.KeyValue{}, base...), attrRequestStream.Bool(true))
	}
	ctx, span := e.tracer.Start(ctx, info.SpanName(),
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithTimestamp(info.Start),
		trace.WithAttributes(startAttrs...))
	return ctx, &callSpan{ctx: ctx, span: span, start: info.Start, base: base, m: &e.metrics}
}

type callSpan struct {
	ctx   context.Context
	span  trace.Span
	start time.Time
	base  []attribute.KeyValue
	m     *instruments
}

func (s *callSpan) FirstChunk(at time.Time) {
	ttfc := at.Sub(s.start).Seconds()
	s.span.SetAttributes(attrTTFC.Float64(ttfc))
	s.m.ttfc.Record(s.ctx, ttfc, metric.WithAttributes(s.base...))
}

func (s *callSpan) End(at time.Time, out application.CallOutcome) {
	attrs := []attribute.KeyValue{attrHTTPStatus.Int(out.Status)}
	if out.Tape != "" {
		attrs = append(attrs, attrTapeName.String(out.Tape))
	}
	if out.ResponseID != "" {
		attrs = append(attrs, attrResponseID.String(out.ResponseID))
	}
	if len(out.FinishReasons) > 0 {
		attrs = append(attrs, attrFinishReasons.StringSlice(out.FinishReasons))
	}
	if u := out.Usage; u.Reported {
		attrs = append(attrs, attrInputTokens.Int(u.Input), attrOutputTokens.Int(u.Output))
		if u.CacheRead > 0 {
			attrs = append(attrs, attrCacheRead.Int(u.CacheRead))
		}
		if u.CacheWrite > 0 {
			attrs = append(attrs, attrCacheWrite.Int(u.CacheWrite))
		}
	}
	metricAttrs := append([]attribute.KeyValue{}, s.base...)
	if out.ResponseModel != "" {
		rm := attrResponseModel.String(out.ResponseModel)
		attrs = append(attrs, rm)
		metricAttrs = append(metricAttrs, rm)
	}
	if out.ErrorType != "" {
		et := attrErrorType.String(out.ErrorType)
		attrs = append(attrs, et)
		metricAttrs = append(metricAttrs, et)
		s.span.SetStatus(codes.Error, out.ErrorType)
	}
	s.span.SetAttributes(attrs...)
	s.span.End(trace.WithTimestamp(at))

	opt := metric.WithAttributes(metricAttrs...)
	s.m.duration.Record(s.ctx, at.Sub(s.start).Seconds(), opt)
	if u := out.Usage; u.Reported {
		s.m.input.Add(s.ctx, int64(u.Input), opt)
		s.m.output.Add(s.ctx, int64(u.Output), opt)
		s.m.cacheRead.Add(s.ctx, int64(u.CacheRead), opt)
		s.m.cacheWr.Add(s.ctx, int64(u.CacheWrite), opt)
	}
}

// serverAttrs turns the upstream base URL into server.address and server.port.
func serverAttrs(upstream string) []attribute.KeyValue {
	u, err := url.Parse(upstream)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return []attribute.KeyValue{attrServerAddress.String(u.Hostname())}
	}
	return []attribute.KeyValue{attrServerAddress.String(u.Hostname()), attrServerPort.Int(n)}
}

// instanceID is a random id for this process.
func instanceID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
