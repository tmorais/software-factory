// Package telemetry wires OpenTelemetry traces and metrics for factoryd (ADR-0019, P10-D01).
//
// OTLP export is opt-in by the standard OTEL_EXPORTER_OTLP_ENDPOINT variable: when unset, no
// exporter connects anywhere, so tests and the default `make run` stay offline. The Prometheus
// /metrics reader (pull, in process) is always on and needs no endpoint. Only the OTLP/gRPC exporters are used; the standard OTEL_*
// variables (headers, resource attributes, service name) are honoured by the SDK.
package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// ServiceName is the default service.name; OTEL_SERVICE_NAME overrides it.
const ServiceName = "factoryd"

// Enabled reports whether an OTLP endpoint variable is set.
func Enabled() bool { return EnabledIn(os.Getenv) }

// EnabledIn is Enabled over an injectable environment.
func EnabledIn(getenv func(string) string) bool {
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"} {
		if getenv(k) != "" {
			return true
		}
	}
	return false
}

var promHandler atomic.Pointer[http.Handler]

// MetricsHandler serves the Prometheus text exposition of the process meter (GET /metrics). It is
// nil until Setup has run, so a caller mounts the route only when it is non-nil.
func MetricsHandler() http.Handler {
	if h := promHandler.Load(); h != nil {
		return *h
	}
	return nil
}

// Setup installs the global meter provider, always with an in-process Prometheus reader (pull
// only: no network connection is opened, ADR-0015), and, when an OTLP endpoint is configured, the
// OTLP exporters, the tracer provider and the W3C propagator. The returned shutdown always works
// and flushes pending data.
func Setup(ctx context.Context, log *slog.Logger) (func(context.Context) error, error) {
	noop := func(context.Context) error { return nil }
	res, err := resource.New(ctx,
		resource.WithAttributes(attribute.String("service.name", ServiceName)),
		resource.WithFromEnv(), // OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES win
		resource.WithTelemetrySDK(),
	)
	if err != nil {
		return noop, err
	}
	reg := prometheus.NewRegistry()
	pe, err := otelprom.New(otelprom.WithRegisterer(reg), otelprom.WithoutScopeInfo())
	if err != nil {
		return noop, err
	}
	opts := []sdkmetric.Option{sdkmetric.WithReader(pe), sdkmetric.WithResource(res)}
	var tp *sdktrace.TracerProvider
	if Enabled() {
		te, err := otlptracegrpc.New(ctx)
		if err != nil {
			return noop, err
		}
		me, err := otlpmetricgrpc.New(ctx)
		if err != nil {
			return noop, err
		}
		tp = sdktrace.NewTracerProvider(sdktrace.WithBatcher(te), sdktrace.WithResource(res))
		opts = append(opts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(me, sdkmetric.WithInterval(10*time.Second))))
		otel.SetTracerProvider(tp)
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
		log.Info("telemetry enabled (OTLP gRPC)", "service", ServiceName)
	}
	mp := sdkmetric.NewMeterProvider(opts...)
	otel.SetMeterProvider(mp)
	// Exporter failures must never take factoryd down: log and carry on.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(e error) { log.Warn("otel export", "err", e) }))
	var h http.Handler = promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
	promHandler.Store(&h)
	return func(ctx context.Context) error {
		if tp == nil {
			return mp.Shutdown(ctx)
		}
		return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
	}, nil
}
