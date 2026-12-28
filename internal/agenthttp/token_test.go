package agenthttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

// spec: S298-12
func TestAgentAndFrontierCallsCarryTheToken(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer synthetic-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"completed","cost_usd":0,"role":"plan","work_order_id":"wo-1","summary":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	r := &Runner{AgentToken: "synthetic-token"}
	for _, role := range []string{"", "plan"} { // the writer and a frontier role
		_, err := r.call(context.Background(), srv.URL, map[string]any{}, "wo-1", role)
		require.NoError(t, err, "role %q", role)
	}
	require.Equal(t, []string{"Bearer synthetic-token", "Bearer synthetic-token"}, got)

	// A refused call is final and costs nothing.
	ar, err := (&Runner{}).call(context.Background(), srv.URL, map[string]any{}, "wo-1", "")
	var app *temporal.ApplicationError
	require.True(t, errors.As(err, &app), "%v", err)
	require.True(t, app.NonRetryable())
	require.True(t, ar.costKnown)
	require.Zero(t, ar.CostUSD)
	require.Empty(t, got[2], "no token configured: no header")
}
