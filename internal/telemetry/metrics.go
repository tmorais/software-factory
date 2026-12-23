package telemetry

import (
	"context"
	"time"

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

// WorkOrderCreated returns the recorder for accepted Work Orders (factory.workorders.created,
// attribute work_class). No-op until Setup.
func WorkOrderCreated() func(ctx context.Context, workClass string) {
	c, _ := otel.Meter(Scope).Int64Counter("factory.workorders.created",
		metric.WithDescription("Work Orders created, by work class"))
	return func(ctx context.Context, workClass string) {
		c.Add(ctx, 1, metric.WithAttributes(attribute.String("work_class", workClass)))
	}
}

// WorkOrderDuration returns the recorder for the time from creation to a terminal status
// (factory.workorders.duration, seconds, attributes status and work_class).
func WorkOrderDuration() func(ctx context.Context, status, workClass string, d time.Duration) {
	h, _ := otel.Meter(Scope).Float64Histogram("factory.workorders.duration", metric.WithUnit("s"),
		metric.WithDescription("Work Order creation to terminal status"),
		metric.WithExplicitBucketBoundaries(10, 30, 60, 120, 300, 600, 1200, 1800, 3600, 7200, 21600))
	return func(ctx context.Context, status, workClass string, d time.Duration) {
		h.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("status", status), attribute.String("work_class", workClass)))
	}
}

// IntakeObserver returns the recorder for the feedback inbox (spec 278): factory.intake.signals by
// source, factory.intake.decisions by action and factory.intake.publish by result. No text is recorded.
func IntakeObserver() func(ctx context.Context, kind, label string) {
	m := otel.Meter(Scope)
	signals, _ := m.Int64Counter("factory.intake.signals", metric.WithDescription("Feedback signals recorded, by source"))
	decisions, _ := m.Int64Counter("factory.intake.decisions", metric.WithDescription("Owner decisions, by action"))
	publish, _ := m.Int64Counter("factory.intake.publish", metric.WithDescription("Issue publications, by result"))
	return func(ctx context.Context, kind, label string) {
		switch kind {
		case "signal":
			signals.Add(ctx, 1, metric.WithAttributes(attribute.String("source", label)))
		case "decision":
			decisions.Add(ctx, 1, metric.WithAttributes(attribute.String("action", label)))
		case "publish":
			publish.Add(ctx, 1, metric.WithAttributes(attribute.String("result", label)))
		}
	}
}
