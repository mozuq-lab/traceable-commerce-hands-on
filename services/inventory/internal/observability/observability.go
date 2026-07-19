// Package observability owns OpenTelemetry SDK initialization. Per AGENTS.md
// this is the only place (besides application startup) allowed to know how
// telemetry is exported; domain packages never import OpenTelemetry.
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

// Setup installs a global tracer provider exporting OTLP to the collector,
// plus W3C trace-context/baggage propagation. The returned shutdown function
// flushes buffered spans and must be called with a bounded-timeout context.
//
// Telemetry must never take the business down: the exporter connects lazily
// and export failures only surface as internal otel error logs.
func Setup(ctx context.Context, cfg Config, logger *slog.Logger) (func(context.Context) error, error) {
	endpoint := strings.TrimPrefix(strings.TrimPrefix(cfg.OTLPEndpoint, "http://"), "https://")
	if endpoint == "" {
		endpoint = "localhost:4317"
	}

	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("observability: create OTLP exporter: %w", err)
	}

	res, err := resource.Merge(resource.Default(), resource.NewWithAttributes(
		semconv.SchemaURL,
		semconv.ServiceName(cfg.ServiceName),
		semconv.ServiceVersion(cfg.ServiceVersion),
		semconv.ServiceNamespace("traceable-commerce"),
		semconv.DeploymentEnvironmentNameKey.String(cfg.Environment),
	))
	if err != nil {
		return nil, fmt.Errorf("observability: build resource: %w", err)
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
		return nil, fmt.Errorf("observability: create OTLP metric exporter: %w", err)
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

	return func(shutdownCtx context.Context) error {
		var errs []error
		if err := provider.ForceFlush(shutdownCtx); err != nil {
			errs = append(errs, err)
		}
		if err := provider.Shutdown(shutdownCtx); err != nil {
			errs = append(errs, err)
		}
		if err := meterProvider.ForceFlush(shutdownCtx); err != nil {
			errs = append(errs, err)
		}
		if err := meterProvider.Shutdown(shutdownCtx); err != nil {
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}, nil
}

// FlushTimeout bounds how long shutdown waits for buffered telemetry.
const FlushTimeout = 5 * time.Second
