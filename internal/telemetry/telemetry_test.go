package telemetry

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/tmorais/software-factory/internal/lander"
)

func TestSetupIsOfflineNoopWithoutEndpoint(t *testing.T) {
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"} {
		t.Setenv(k, "")
	}
	require.False(t, Enabled())
	shutdown, err := Setup(context.Background(), slog.Default())
	require.NoError(t, err)
	require.NoError(t, shutdown(context.Background()))
}

func TestEnabledByStandardEnv(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://otel-collector:4317")
	require.True(t, Enabled())
}

func TestLanderObserverRecordsHistogramsAndChains(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	prev := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	var chained bool
	obs := LanderObserver(func(context.Context, lander.Metrics) { chained = true })
	obs(context.Background(), lander.Metrics{Repo: "o/r", SlotWait: 2 * time.Second, Total: 5 * time.Second, Outcome: "landed"})
	WorkOrderCounter()(context.Background(), "landed")
	require.True(t, chained)

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	got := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			got[m.Name] = true
			if h, ok := m.Data.(metricdata.Histogram[float64]); ok {
				require.Len(t, h.DataPoints, 1)
				if m.Name == "factory.lander.slot_wait" {
					require.InDelta(t, 2.0, h.DataPoints[0].Sum, 1e-9)
				}
			}
		}
	}
	require.True(t, got["factory.lander.slot_wait"] && got["factory.lander.land_duration"] && got["factory.workorders"], "%v", got)
}

func TestMetricsHandlerExposesInstrumentsOffline(t *testing.T) {
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"} {
		t.Setenv(k, "")
	}
	prev := otel.GetMeterProvider()
	t.Cleanup(func() { otel.SetMeterProvider(prev) })
	shutdown, err := Setup(context.Background(), slog.Default())
	require.NoError(t, err)
	t.Cleanup(func() { _ = shutdown(context.Background()) })

	ctx := context.Background()
	WorkOrderCounter()(ctx, "landed")
	WorkOrderCreated()(ctx, "bugfix")
	WorkOrderDuration()(ctx, "landed", "bugfix", 90*time.Second)
	LanderObserver(nil)(ctx, lander.Metrics{Repo: "o/r", SlotWait: time.Second, Total: 3 * time.Second, Outcome: "landed"})

	h := MetricsHandler()
	require.NotNil(t, h)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/metrics", nil))
	body := rr.Body.String()
	for _, want := range []string{
		`factory_workorders_total{`, `status="landed"`,
		`factory_workorders_created_total{`, `work_class="bugfix"`,
		`factory_workorders_duration_seconds_bucket{`,
		`factory_lander_land_duration_seconds_bucket{`,
	} {
		require.Contains(t, body, want)
	}
	require.NotContains(t, body, "work_order_id")
}
