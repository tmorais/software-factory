// Package telemetry wires OpenTelemetry traces and metrics for factoryd (ADR-0019, P10-D01).
//
// It is opt-in by the standard OTEL_EXPORTER_OTLP_ENDPOINT variable: when unset, Setup installs
// nothing, the global providers stay no-ops and no network connection is made, so tests and the
// default `make run` stay offline. Only the OTLP/gRPC exporters are used; the standard OTEL_*
// variables (headers, resource attributes, service name) are honoured by the SDK.
package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// ServiceName is the default service.name; OTEL_SERVICE_NAME overrides it.
const ServiceName = "factoryd"

// Enabled reports whether an OTLP endpoint variable is set.
func Enabled() bool {
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}

// Setup installs the global tracer/meter providers and the W3C propagator when telemetry is
// enabled. The returned shutdown always works and flushes pending data.
func Setup(ctx context.Context, log *slog.Logger) (func(context.Context) error, error) {
	noop := func(context.Context) error { return nil }
	if !Enabled() {
		return noop, nil
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(attribute.String("service.name", ServiceName)),
		resource.WithFromEnv(), // OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES win
		resource.WithTelemetrySDK(),
	)
	if err != nil {
		return noop, err
	}
	te, err := otlptracegrpc.New(ctx)
	if err != nil {
		return noop, err
	}
	me, err := otlpmetricgrpc.New(ctx)
	if err != nil {
		return noop, err
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(te), sdktrace.WithResource(res))
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(me, sdkmetric.WithInterval(10*time.Second))),
		sdkmetric.WithResource(res))
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	// Exporter failures must never take factoryd down: log and carry on.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(e error) { log.Warn("otel export", "err", e) }))
	log.Info("telemetry enabled (OTLP gRPC)", "service", ServiceName)
	return func(ctx context.Context) error {
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}, nil
}
