package selfruntime_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/selfruntime"
)

func agent(t *testing.T, body string, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/ping", r.URL.Path)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func ping(provider, model, endpoint string) string {
	return `{"status":"Healthy","model":{"provider":"` + provider + `","model_id":"` + model + `","base_url":"` + endpoint + `"}}`
}

// spec: S109-4
// spec: S159-1
func TestSelfProfileAgentEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		wantErr    string
	}{
		{"gateway", ping("anthropic", "claude-sonnet-5-6", "http://model-gateway:8088"), 200, ""},
		{"previous local model", ping("ollama", "qwen3.8:27b", "http://host.docker.internal:11434"), 200, "provider"},
		{"ollama at the gateway", ping("ollama", "claude-sonnet-5-6", "http://model-gateway:8088"), 200, "provider"},
		{"bedrock", ping("bedrock", "claude-sonnet-5-6", "http://model-gateway:8088"), 200, "provider"},
		{"previous model at the gateway", ping("anthropic", "qwen3.8:27b", "http://model-gateway:8088"), 200, "model"},
		{"model drift", ping("anthropic", "claude-sonnet-5-5", "http://model-gateway:8088"), 200, "model"},
		{"public API, gateway bypassed", ping("anthropic", "claude-sonnet-5-6", "https://api.anthropic.com"), 200, "endpoint"},
		{"remote host", ping("anthropic", "claude-sonnet-5-6", "http://model-gateway.evil.test:8088"), 200, "endpoint"},
		{"https scheme", ping("anthropic", "claude-sonnet-5-6", "https://model-gateway:8088"), 200, "endpoint"},
		{"omitted port", ping("anthropic", "claude-sonnet-5-6", "http://model-gateway"), 200, "endpoint"},
		{"other port", ping("anthropic", "claude-sonnet-5-6", "http://model-gateway:9999"), 200, "endpoint"},
		{"path published", ping("anthropic", "claude-sonnet-5-6", "http://model-gateway:8088/secret-path"), 200, "endpoint"},
		{"empty after rejection", ping("anthropic", "claude-sonnet-5-6", ""), 200, "endpoint"},
		{"ollama-only evidence", `{"model":{"provider":"anthropic","model_id":"claude-sonnet-5-6","ollama_host":"http://model-gateway:8088"}}`, 200, "endpoint"},
		{"missing evidence", `{"status":"Healthy"}`, 200, "evidence"},
		{"unhealthy", ping("anthropic", "claude-sonnet-5-6", "http://model-gateway:8088"), 503, "ping"},
		{"not json", `nope`, 200, "evidence"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := selfruntime.Verify(context.Background(), nil, agent(t, tc.body, tc.status))
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
	// Unreachable agent: no evidence, no eligibility.
	require.Error(t, selfruntime.Verify(context.Background(), nil, "http://127.0.0.1:1"))
}
