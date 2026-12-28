package agenthttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// The agent call carries the W3C traceparent of the calling span, so the agent's GenAI spans
// join the factoryd trace (ADR-0019). Without a global propagator it sends none.
func TestInvokePropagatesTraceparent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("traceparent")
		_, _ = w.Write([]byte(`{"status":"completed"}`))
	}))
	t.Cleanup(srv.Close)

	prevP := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(prevP) })

	tp := sdktrace.NewTracerProvider()
	ctx, sp := tp.Tracer("test").Start(context.Background(), "parent")
	defer sp.End()

	r := &Runner{AgentURL: srv.URL}
	_, err := r.invoke(ctx, wo(), "task", "/tmp/tree", 0)
	require.NoError(t, err)
	require.Contains(t, got, sp.SpanContext().TraceID().String())
}
