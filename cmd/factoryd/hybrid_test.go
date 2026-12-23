package main

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/agenthttp"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
)

// spec: S87-4
func TestAgentModes(t *testing.T) {
	t.Setenv("FACTORY_AGENT", "")
	require.Equal(t, "hybrid", defaultAgentMode())
	t.Setenv("GITHUB_TOKEN", "test")
	t.Setenv("GITHUB_APP_ID", "")
	t.Setenv("GITHUB_APP_INSTALLATION_ID", "")
	t.Setenv("GITHUB_APP_PRIVATE_KEY_FILE", "")
	for _, mode := range []string{"hybrid", "http", "fake"} {
		t.Setenv("FACTORY_AGENT", mode)
		a, err := buildAgent(slog.Default(), nil, defaultAgentMode(), "http://worker", "", "", "", &agenthttp.Hybrid{}, killswitch.Static{})
		require.NoError(t, err)
		if mode == "fake" {
			require.IsType(t, &fakes.Agent{}, a)
			continue
		}
		require.Equal(t, mode == "hybrid", a.(*agenthttp.Runner).Hybrid != nil)
		// spec: S248-7
		require.NotNil(t, a.(*agenthttp.Runner).Kill)
		_, err = buildAgent(slog.Default(), nil, mode, "http://worker", "", "", "", &agenthttp.Hybrid{}, nil)
		require.ErrorContains(t, err, "kill switch")
	}
}
