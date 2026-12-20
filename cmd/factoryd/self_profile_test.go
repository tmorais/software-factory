package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/playbook"
)

func fakeAgent(t *testing.T, provider, model, host string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		body := map[string]any{"status": "Healthy"}
		if provider != "" {
			body["model"] = map[string]string{"provider": provider, "model_id": model, "ollama_host": host}
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// spec: S109-4
// spec: S159-1
func TestSelfProfile(t *testing.T) {
	selfProbeAttempts = 1
	key := writeKey(t)
	appEnv := map[string]string{
		"GITHUB_APP_ID": "1", "GITHUB_APP_INSTALLATION_ID": "2", "GITHUB_APP_PRIVATE_KEY_FILE": key,
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://otel-collector:4317",
	}
	good := func() string { return fakeAgent(t, "ollama", "qwen3.8:27b", "http://host.docker.internal:11434") }
	modes := func(m map[string]string, agentURL string) api.AdapterModes {
		return selfModes(context.Background(), api.AdapterModes{
			Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres",
		}, env(m), "", agentURL)
	}
	copyEnv := func(change func(map[string]string)) map[string]string {
		m := map[string]string{}
		for k, v := range appEnv {
			m[k] = v
		}
		if change != nil {
			change(m)
		}
		return m
	}

	eligible := modes(copyEnv(nil), good())
	require.Len(t, eligible.WorkerQueues(), 2, "ordinary queue plus the self-hosting queue")
	require.Equal(t, playbook.TaskQueue, eligible.WorkerQueues()[0])

	for _, tc := range []struct {
		name  string
		env   map[string]string
		agent string
		want  string
	}{
		{"token only", copyEnv(func(m map[string]string) {
			delete(m, "GITHUB_APP_ID")
			delete(m, "GITHUB_APP_INSTALLATION_ID")
			delete(m, "GITHUB_APP_PRIVATE_KEY_FILE")
			m["GITHUB_TOKEN"] = "pat-synthetic"
		}), good(), "github=github-app"},
		{"incomplete app", copyEnv(func(m map[string]string) { delete(m, "GITHUB_APP_ID") }), good(), "github=github-app"},
		{"no otlp", copyEnv(func(m map[string]string) { delete(m, "OTEL_EXPORTER_OTLP_ENDPOINT") }), good(), "otlp=configured"},
		{"hybrid-style hosted model", copyEnv(nil), fakeAgent(t, "anthropic", "claude-sonnet-5-5", "http://localhost:11434"), "agent-model"},
		{"remote host", copyEnv(nil), fakeAgent(t, "ollama", "qwen3.8:27b", "http://ollama.example.com:11434"), "agent-model"},
		{"model drift", copyEnv(nil), fakeAgent(t, "ollama", "llama3.1:8b", "http://localhost:11434"), "agent-model"},
		{"missing evidence", copyEnv(nil), fakeAgent(t, "", "", ""), "agent-model"},
		{"agent down", copyEnv(nil), "http://127.0.0.1:1", "agent-model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := modes(tc.env, tc.agent)
			require.False(t, m.GitHubAuth == "github-app" && m.OTLP && m.LocalModel, tc.want)
			// Only the self queue is withheld: ordinary Work Orders keep their worker.
			require.Equal(t, []string{playbook.TaskQueue}, m.WorkerQueues())
		})
	}

	t.Run("non-http agent never probes", func(t *testing.T) {
		m := selfModes(context.Background(), api.AdapterModes{Agent: "hybrid"}, env(copyEnv(nil)), "", good())
		require.False(t, m.LocalModel)
	})
}

// A valid startup verdict must not outlive the agent it described: each admission asks again.
// spec: S159-1
func TestSelfModelCheckUsesCurrentEvidence(t *testing.T) {
	var current atomic.Value
	current.Store("qwen3.8:27b")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "Healthy", "model": map[string]string{
			"provider": "ollama", "model_id": current.Load().(string), "ollama_host": "http://localhost:11434"}})
	}))
	t.Cleanup(srv.Close)
	check := selfModelCheck("http", srv.URL)
	require.NoError(t, check(context.Background()))
	current.Store("llama3.1:8b") // agent restarted on another model after startup
	require.Error(t, check(context.Background()))
	srv.Close() // agent gone
	require.Error(t, check(context.Background()))
	require.Error(t, selfModelCheck("hybrid", srv.URL)(context.Background()))
}
