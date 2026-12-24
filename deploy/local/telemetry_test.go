package local_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestTelemetryTopology(t *testing.T) {
	var cfg struct {
		Services map[string]struct {
			Networks, Profiles, Ports, Command []string
			Image                              string
			ReadOnly                           bool     `yaml:"read_only"`
			CapDrop                            []string `yaml:"cap_drop"`
			SecurityOpt                        []string `yaml:"security_opt"`
		}
		Networks map[string]struct{ Internal bool }
	}
	data, err := os.ReadFile("docker-compose.yml")
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	// spec: S69-5
	require.ElementsMatch(t, []string{"127.0.0.1:7233:7233", "127.0.0.1:8233:8233"}, cfg.Services["temporal"].Ports)
	// spec: S73-1
	for _, name := range []string{"otel-collector", "jaeger"} {
		svc := cfg.Services[name]
		require.Equal(t, []string{"otel"}, svc.Profiles)
		require.Empty(t, svc.Ports)
		require.NotEmpty(t, svc.Networks)
		for _, network := range svc.Networks {
			require.True(t, cfg.Networks[network].Internal, "%s must not have an external route via %s", name, network)
		}
	}
	// spec: S73-2
	require.ElementsMatch(t, []string{"agent-net", "obs"}, cfg.Services["otel-collector"].Networks)
	require.Equal(t, []string{"obs"}, cfg.Services["jaeger"].Networks)
	require.Contains(t, cfg.Services["factoryd"].Networks, "obs")
	require.Contains(t, cfg.Services["agent-upgrader"].Networks, "agent-net")
	for _, name := range []string{"ci-runner", "agent-upgrader"} {
		require.Contains(t, cfg.Services, name)
		require.NotContains(t, cfg.Services[name].Networks, "obs")
	}
	require.NotContains(t, cfg.Services["ci-runner"].Networks, "agent-net")
	// spec: S73-3
	relay := cfg.Services["host-edge-otel"]
	require.Equal(t, []string{"otel"}, relay.Profiles)
	require.Equal(t, "software-factory/egress:local", relay.Image)
	require.ElementsMatch(t, []string{"default", "obs"}, relay.Networks)
	require.True(t, relay.ReadOnly)
	require.Contains(t, relay.CapDrop, "ALL")
	require.Contains(t, relay.SecurityOpt, "no-new-privileges:true")
	require.NotEmpty(t, relay.Command)
	require.Equal(t, "relay", relay.Command[0])
	var ports, targets []string
	for port, target := range map[string]string{"4317": "otel-collector", "4318": "otel-collector", "8889": "otel-collector", "16686": "jaeger"} {
		ports = append(ports, "127.0.0.1:"+port+":"+port)
		targets = append(targets, port+"="+target+":"+port)
	}
	require.ElementsMatch(t, ports, relay.Ports)
	require.ElementsMatch(t, targets, relay.Command[1:])
}

// spec: S63-2
func TestTemporalStorageIsolation(t *testing.T) {
	var cfg struct {
		Services map[string]struct{ Networks, Volumes []string }
		Networks map[string]struct{ Internal bool }
	}
	data, err := os.ReadFile("docker-compose.yml")
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	require.ElementsMatch(t, []string{"default", "control"}, cfg.Services["temporal"].Networks)
	require.True(t, cfg.Networks["control"].Internal)
	require.Equal(t, []string{"temporaldata:/home/temporal"}, cfg.Services["temporal"].Volumes)
	for name, svc := range cfg.Services {
		if name != "temporal" {
			for _, mount := range svc.Volumes {
				require.NotRegexp(t, "^temporaldata(:|$)", mount, name)
			}
		}
	}
}

func TestComposePortBindingsAreConsistent(t *testing.T) {
	files, err := filepath.Glob("docker-compose*.yml")
	require.NoError(t, err)
	checked := 0
	for _, file := range files {
		var cfg struct {
			Services map[string]struct{ Ports []string }
		}
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		require.NoError(t, yaml.Unmarshal(data, &cfg), file)
		for name, svc := range cfg.Services {
			for _, port := range svc.Ports {
				checked++
				require.True(t, strings.HasPrefix(port, "127.0.0.1:"), "%s: %s publishes %q without 127.0.0.1", file, name, port)
			}
		}
	}
	require.NotZero(t, checked)
}
