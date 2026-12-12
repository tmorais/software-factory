package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/tmorais/software-factory/internal/lander"
)

// Scope is the instrumentation scope name for factory metrics and spans.
const Scope = "github.com/tmorais/software-factory"

// LanderObserver returns a lander.Lander.Observe hook recording the step-6 metrics as histograms
// factory.lander.slot_wait and factory.lander.land_duration (seconds), attributed by outcome and
// repo. next, when set, is also called (keeps the slog line). It uses the global MeterProvider,
// so it records nothing unless Setup enabled telemetry.
func LanderObserver(next func(context.Context, lander.Metrics)) func(context.Context, lander.Metrics) {
	m := otel.Meter(Scope)
	slot, _ := m.Float64Histogram("factory.lander.slot_wait", metric.WithUnit("s"),
		metric.WithDescription("Time waiting for the per-repo merge slot"))
	total, _ := m.Float64Histogram("factory.lander.land_duration", metric.WithUnit("s"),
		metric.WithDescription("Whole Land call, slot wait included"))
	return func(ctx context.Context, lm lander.Metrics) {
		attrs := metric.WithAttributes(attribute.String("outcome", lm.Outcome), attribute.String("repo", lm.Repo))
		slot.Record(ctx, lm.SlotWait.Seconds(), attrs)
		total.Record(ctx, lm.Total.Seconds(), attrs)
		if next != nil {
			next(ctx, lm)
		}
	}
}

// WorkOrderCounter returns a recorder for Work Order status transitions (factory.workorders,
// attribute status); terminal statuses give the outcome counts. No-op without Setup.
func WorkOrderCounter() func(ctx context.Context, status string) {
	c, _ := otel.Meter(Scope).Int64Counter("factory.workorders",
		metric.WithDescription("Work Order status transitions by status"))
	return func(ctx context.Context, status string) {
		c.Add(ctx, 1, metric.WithAttributes(attribute.String("status", status)))
	}
}
