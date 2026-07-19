// Package observability owns OpenTelemetry SDK initialization. Per AGENTS.md
// this is the only place (besides application startup) allowed to know how
// telemetry is exported; domain packages never import OpenTelemetry. Started
// as a copy of services/inventory's package of the same name and still shares
// its conventions where they apply (4-attr resource, same sampler(cfg)
// helper, same propagator setup), but Setup's return type is worker-specific:
// it returns a Providers value exposing Flush separately from Shutdown,
// because this module's cmd/lambda binary must force-flush after every
// invocation without tearing the SDK down — a need the long-lived
// inventory/api processes (single shutdown closure at exit) never have.
package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	// Must match the schema version resource.Default() uses (SDK v1.44 →
	// 1.41.0), or resource.Merge fails with a schema conflict.
	semconv "go.opentelemetry.io/otel/semconv/v1.41.0"
)

type Config struct {
	ServiceName    string
	ServiceVersion string
	// Environment feeds deployment.environment.name (e.g. "local").
	Environment string
	// OTLPEndpoint is the collector's gRPC endpoint, e.g. "localhost:4317".
	// Scheme prefixes are tolerated and stripped.
	OTLPEndpoint string
	// SamplerRatio selects the trace sampler. nil (unset TRACE_SAMPLER_RATIO)
	// keeps the local-learning default of AlwaysSample; a value in [0, 1]
	// switches to ParentBased(TraceIDRatioBased) for production-like setups.
	SamplerRatio *float64
}

// sampler returns AlwaysSample unless a ratio is configured; ratio mode is
// ParentBased so a child never contradicts its parent's decision (plan 11.7).
func sampler(cfg Config) sdktrace.Sampler {
	if cfg.SamplerRatio == nil {
		return sdktrace.AlwaysSample()
	}
	return sdktrace.ParentBased(sdktrace.TraceIDRatioBased(*cfg.SamplerRatio))
}

// Providers bundles the tracer and meter providers Setup installs as
// globals, exposing Flush (safe to call repeatedly, e.g. once per Lambda
// invocation in cmd/lambda) separately from Shutdown (call exactly once, at
// process exit, as cmd/worker does). Splitting the two matters because
// Lambda freezes the process between invocations and may resume the same
// one for the next invocation: a full Shutdown after every invocation would
// tear down the SDK a still-warm container needs for its next message.
type Providers struct {
	tracerProvider *sdktrace.TracerProvider
	meterProvider  *sdkmetric.MeterProvider
}

// Flush forces every buffered span/metric out to the collector without
// shutting the SDK down. The zero value is a safe no-op, matching the
// "telemetry must never take the business down" rule for the case where
// Setup itself failed.
func (p Providers) Flush(ctx context.Context) error {
	var errs []error
	if p.tracerProvider != nil {
		if err := p.tracerProvider.ForceFlush(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if p.meterProvider != nil {
		if err := p.meterProvider.ForceFlush(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Shutdown flushes then permanently shuts both providers down. Call once, at
// process exit (cmd/worker's deferred shutdown path). cmd/lambda must never
// call this between invocations — use Flush instead.
func (p Providers) Shutdown(ctx context.Context) error {
	var errs []error
	if err := p.Flush(ctx); err != nil {
		errs = append(errs, err)
	}
	if p.tracerProvider != nil {
		if err := p.tracerProvider.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if p.meterProvider != nil {
		if err := p.meterProvider.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Setup installs a global tracer provider exporting OTLP to the collector,
// plus W3C trace-context/baggage propagation. The returned Providers value
// flushes/shuts down buffered telemetry and must be used with a
// bounded-timeout context.
//
// Telemetry must never take the business down: the exporter connects lazily
// and export failures only surface as internal otel error logs.
func Setup(ctx context.Context, cfg Config, logger *slog.Logger) (Providers, error) {
	endpoint := strings.TrimPrefix(strings.TrimPrefix(cfg.OTLPEndpoint, "http://"), "https://")
	if endpoint == "" {
		endpoint = "localhost:4317"
	}

	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return Providers{}, fmt.Errorf("observability: create OTLP exporter: %w", err)
	}

	res, err := resource.Merge(resource.Default(), resource.NewWithAttributes(
		semconv.SchemaURL,
		semconv.ServiceName(cfg.ServiceName),
		semconv.ServiceVersion(cfg.ServiceVersion),
		semconv.ServiceNamespace("traceable-commerce"),
		semconv.DeploymentEnvironmentNameKey.String(cfg.Environment),
	))
	if err != nil {
		return Providers{}, fmt.Errorf("observability: build resource: %w", err)
	}

	provider := sdktrace.NewTracerProvider(
		// Local learning environment: sample everything (plan 11.7).
		// Production-like setups switch to ParentBased+Ratio via config
		// (TRACE_SAMPLER_RATIO).
		sdktrace.WithSampler(sampler(cfg)),
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(provider)

	// Metrics (M10): a periodic OTLP push to the collector, which re-exposes
	// them in Prometheus format. otelhttp/otelgrpc pick the global meter
	// provider up automatically; custom business metrics use otel.Meter.
	metricExporter, err := otlpmetricgrpc.New(ctx,
		otlpmetricgrpc.WithEndpoint(endpoint),
		otlpmetricgrpc.WithInsecure(),
	)
	if err != nil {
		return Providers{}, fmt.Errorf("observability: create OTLP metric exporter: %w", err)
	}
	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter,
			// Short interval so the lab sees fresh numbers quickly.
			sdkmetric.WithInterval(5*time.Second))),
	)
	otel.SetMeterProvider(meterProvider)

	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	// Export failures (collector down, network) are logged, never fatal.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		logger.Warn("telemetry export problem", "error", err)
	}))

	return Providers{tracerProvider: provider, meterProvider: meterProvider}, nil
}

// FlushTimeout bounds how long shutdown waits for buffered telemetry.
const FlushTimeout = 5 * time.Second
