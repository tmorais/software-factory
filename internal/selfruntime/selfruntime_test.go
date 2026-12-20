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

func ping(provider, model, host string) string {
	return `{"status":"Healthy","model":{"provider":"` + provider + `","model_id":"` + model + `","ollama_host":"` + host + `"}}`
}

// spec: S109-4
// spec: S159-1
func TestSelfProfileAgentEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		wantErr    string
	}{
		{"docker host", ping("ollama", "qwen3.8:27b", "http://host.docker.internal:11434"), 200, ""},
		{"localhost", ping("ollama", "qwen3.8:27b", "http://localhost:11434"), 200, ""},
		{"loopback", ping("ollama", "qwen3.8:27b", "http://127.0.0.1:11434"), 200, ""},
		{"anthropic", ping("anthropic", "qwen3.8:27b", "http://localhost:11434"), 200, "provider"},
		{"bedrock", ping("bedrock", "qwen3.8:27b", "http://localhost:11434"), 200, "provider"},
		{"model drift", ping("ollama", "llama3.1:8b", "http://localhost:11434"), 200, "model"},
		{"remote host", ping("ollama", "qwen3.8:27b", "http://ollama.example.com:11434"), 200, "local"},
		{"remote ip", ping("ollama", "qwen3.8:27b", "http://10.0.0.5:11434"), 200, "local"},
		{"https scheme", ping("ollama", "qwen3.8:27b", "https://localhost:11434"), 200, "local"},
		{"omitted port resolves to 80", ping("ollama", "qwen3.8:27b", "http://localhost"), 200, "11434"},
		{"omitted port with slash", ping("ollama", "qwen3.8:27b", "http://localhost/"), 200, "11434"},
		{"explicit port 80", ping("ollama", "qwen3.8:27b", "http://localhost:80"), 200, "11434"},
		{"path published", ping("ollama", "qwen3.8:27b", "http://localhost:11434/secret-path"), 200, "11434"},
		{"empty host from path rejection", ping("ollama", "qwen3.8:27b", ""), 200, "11434"},
		{"other port", ping("ollama", "qwen3.8:27b", "http://localhost:9999"), 200, "local"},
		{"lookalike host", ping("ollama", "qwen3.8:27b", "http://localhost.evil.test:11434"), 200, "local"},
		{"missing evidence", `{"status":"Healthy"}`, 200, "evidence"},
		{"unhealthy", ping("ollama", "qwen3.8:27b", "http://localhost:11434"), 503, "ping"},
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
