package agenthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
)

// spec: S109-4
// spec: S159-1
func TestSelfTargetReverifiesAgentModelAtExecution(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		host        string
		self        bool
		wantCalls   int32
		wantErr     bool
	}{
		{"pinned local", "qwen3.8:27b", "http://host.docker.internal:11434", true, 1, false},
		{"drifted model", "llama3.1:8b", "http://host.docker.internal:11434", true, 0, true},
		{"omitted port", "qwen3.8:27b", "http://host.docker.internal", true, 0, true},
		{"wrong port", "qwen3.8:27b", "http://host.docker.internal:9999", true, 0, true},
		{"drift ignored for ordinary targets", "llama3.1:8b", "http://host.docker.internal:11434", false, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			var invocations atomic.Int32
			agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/ping":
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "Healthy", "model": map[string]string{
						"provider": "ollama", "model_id": tc.model, "ollama_host": tc.host}})
				case "/invocations":
					invocations.Add(1)
					var p map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
					require.NoError(t, os.WriteFile(filepath.Join(p["workspace"].(string), "requirements.txt"), []byte("requests==2.32.3\n"), 0o644))
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "cost_usd": 0.0, "model": "ollama/test", "summary": "bumped"})
				}
			}))
			t.Cleanup(agent.Close)
			f.runner.AgentURL = agent.URL
			w := wo()
			if tc.self {
				w.Target.Repo = killswitch.DefaultSelfRepo
				w.Plan.Contracts = []string{"issue:" + killswitch.DefaultSelfRepo + "#159", "spec:docs/specs/159-self-runtime.md"}
			}
			_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
			require.Equal(t, tc.wantCalls, invocations.Load())
			if tc.wantErr {
				require.Equal(t, "SelfRuntimeDrift", nonRetryableType(err))
				return
			}
			require.NoError(t, err)
		})
	}
}
