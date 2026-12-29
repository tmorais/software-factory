package local_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

type isolationService struct {
	Environment map[string]string
	Networks    map[string]any
	Ports       []any
}

func renderIsolation(t *testing.T, overlay bool, extra ...string) map[string]isolationService {
	t.Helper()
	var cfg struct{ Services map[string]isolationService }
	require.NoError(t, json.Unmarshal(render(t, overlay, extra...), &cfg))
	return cfg.Services
}

// members lists the services attached to a network.
func members(svc map[string]isolationService, network string) []string {
	var out []string
	for name, s := range svc {
		if _, ok := s.Networks[network]; ok {
			out = append(out, name)
		}
	}
	return out
}

// spec: S298-2
// spec: S298-6
func TestModelKeyStaysInTheGateway(t *testing.T) {
	const key = "sk-synthetic-model-key"
	for _, overlay := range []bool{false, true} {
		svc := renderIsolation(t, overlay, "FACTORY_MODEL_PROVIDER=anthropic", "ANTHROPIC_API_KEY="+key)
		for name, s := range svc {
			for k, v := range s.Environment {
				require.Equal(t, name == "model-gateway" && k == "ANTHROPIC_API_KEY", v == key, "%s %s", name, k)
			}
		}
		a := svc["agent-upgrader"].Environment
		require.Equal(t, "http://model-gateway:8088", a["ANTHROPIC_BASE_URL"])
		require.Equal(t, "gateway-placeholder", a["ANTHROPIC_API_KEY"])
		require.Contains(t, a["NO_PROXY"], "model-gateway")
		require.Contains(t, a["no_proxy"], "model-gateway")
		require.Equal(t, "1", svc["egress-agent"].Environment["EGRESS_MODEL_VIA_GATEWAY"])
		require.ElementsMatch(t, []string{"agent-upgrader", "model-gateway"}, members(svc, "model"))
		require.ElementsMatch(t, []string{"model-gateway", "egress-frontier"}, members(svc, "gateway-egress"))
		require.Empty(t, svc["model-gateway"].Ports)
		require.Len(t, svc["model-gateway"].Networks, 2)
	}
}

// spec: S298-10
// spec: S298-15
func TestOnlyFactorydAndTheGatewayHoldTheAgentToken(t *testing.T) {
	svc := renderIsolation(t, false, "FACTORY_AGENT_TOKEN=synthetic-token", "FACTORY_AGENT_TOKEN_SHA256=synthetic-digest")
	for name, s := range svc {
		for k, v := range s.Environment {
			require.Equal(t, (name == "factoryd" || name == "model-gateway") && k == "FACTORY_AGENT_TOKEN", v == "synthetic-token", "%s %s", name, k)
		}
	}
	for _, name := range []string{"agent-upgrader", "frontier"} {
		require.Equal(t, "synthetic-digest", svc[name].Environment["FACTORY_AGENT_TOKEN_SHA256"], name)
	}
	// Without either, the stack still renders; the services then refuse every invocation.
	require.Empty(t, renderIsolation(t, false)["agent-upgrader"].Environment["FACTORY_AGENT_TOKEN_SHA256"])
}

// spec: S298-14
func TestSelfHostingPublishesNoTemporalPort(t *testing.T) {
	plain, self := renderIsolation(t, false), renderIsolation(t, true)

	require.Len(t, plain["temporal"].Ports, 2)
	require.Len(t, plain["temporal"].Networks, 2)
	require.Empty(t, plain["factoryd"].Environment["TEMPORAL_UI_URL"])

	require.Empty(t, self["temporal"].Ports)
	require.Len(t, self["temporal"].Networks, 1)
	require.Contains(t, self["temporal"].Networks, "control")
	require.ElementsMatch(t, []string{"temporal", "flagd", "factoryd"}, members(self, "control"))
	require.Equal(t, "off", self["factoryd"].Environment["TEMPORAL_UI_URL"])
	require.Equal(t, "temporal:7233", self["factoryd"].Environment["TEMPORAL_ADDRESS"])
}

// The gateway has one upstream, fixed in the file: nothing in the environment can point the key elsewhere.
// spec: S298-4
func TestGatewayUpstreamIsFixed(t *testing.T) {
	b, err := os.ReadFile("../docker/model-gateway/Caddyfile")
	require.NoError(t, err)
	require.Contains(t, string(b), "reverse_proxy https://api.anthropic.com {")
	require.NotContains(t, string(b), "{$")
}
