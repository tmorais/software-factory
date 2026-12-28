package local_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/selfruntime"
)

type renderedService struct {
	Environment map[string]string
}

// renderSelf renders the self-hosting stack from a temp copy of deploy/local with a synthetic
// App key, so no real secret or build context is needed. extra lines override the example.
func renderSelf(t *testing.T, extra ...string) map[string]renderedService {
	t.Helper()
	var cfg struct{ Services map[string]renderedService }
	require.NoError(t, json.Unmarshal(render(t, true, extra...), &cfg))
	return cfg.Services
}

// render returns `docker compose config` as JSON, with or without the self-hosting overlay.
func render(t *testing.T, overlay bool, extra ...string) []byte {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed: rendered Compose check not run")
	}
	dir := t.TempDir()
	for _, f := range []string{"docker-compose.yml", "docker-compose.github-app.yml", "docker-compose.selfhost.yml", "self-hosting.env.example"} {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, f), b, 0o600))
	}
	require.NoError(t, os.Mkdir(filepath.Join(dir, "secrets"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "secrets", "github-app.pem"), []byte("synthetic"), 0o600))
	if len(extra) > 0 { // later assignments win in an env file
		f, err := os.OpenFile(filepath.Join(dir, "self-hosting.env.example"), os.O_APPEND|os.O_WRONLY, 0o600)
		require.NoError(t, err)
		_, err = f.WriteString("\n" + strings.Join(extra, "\n") + "\n")
		require.NoError(t, err)
		require.NoError(t, f.Close())
	}
	args := []string{"compose", "-f", "docker-compose.yml", "-f", "docker-compose.github-app.yml"}
	if overlay {
		args = append(args, "-f", "docker-compose.selfhost.yml")
	}
	args = append(args, "--env-file", "self-hosting.env.example", "--profile", "app", "--profile", "otel", "config", "--format", "json")
	cmd := exec.Command("docker", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")} // docker needs HOME for its CLI plugins; GITHUB_*/ANTHROPIC_* from the caller must not leak in
	out, err := cmd.Output()
	require.NoError(t, err)
	return out
}

// spec: S109-4
// spec: S159-1
func TestSelfProfileRendersEligibleStack(t *testing.T) {
	svc := renderSelf(t)
	f, a := svc["factoryd"].Environment, svc["agent-upgrader"].Environment
	for k, want := range map[string]string{
		"FACTORY_AGENT": "http", "FACTORY_CI": "container", "FACTORY_RISK": "rules", "FACTORY_LANDER": "github",
		"FACTORY_POLICY": "cedar", "FACTORY_STORE": "postgres", "FACTORY_AUDIT": "postgres",
	} {
		require.Equal(t, want, f[k], k)
	}
	require.NotEmpty(t, f["GITHUB_APP_ID"])
	require.NotEmpty(t, f["GITHUB_APP_INSTALLATION_ID"])
	require.Equal(t, "/run/secrets/github-app.pem", f["GITHUB_APP_PRIVATE_KEY_FILE"])
	require.Empty(t, f["GITHUB_TOKEN"], "self-hosting must run on the App, not a PAT")
	require.Equal(t, "http://otel-collector:4317", f["OTEL_EXPORTER_OTLP_ENDPOINT"])
	require.Equal(t, "http://agent-upgrader:8080", f["AGENT_URL"])

	require.Equal(t, "anthropic", a["FACTORY_MODEL_PROVIDER"])
	require.Equal(t, "claude-sonnet-5-6", a["FACTORY_MODEL_ID"])
	require.Equal(t, selfruntime.Endpoint, a["ANTHROPIC_BASE_URL"])
	require.Equal(t, "16384", a["FACTORY_MODEL_CONTEXT_TOKENS"])    // spec: S243-5
	require.Equal(t, "gateway-placeholder", a["ANTHROPIC_API_KEY"]) // no real key in the agent (spec 298)
	require.Equal(t, "http://otel-collector:4318", a["OTEL_EXPORTER_OTLP_ENDPOINT"])
	for k := range a {
		require.NotContains(t, k, "GITHUB", "the agent never sees GitHub credentials")
	}
}

// spec: S159-1
func TestSelfProfileExampleHoldsPlaceholdersOnly(t *testing.T) {
	b, err := os.ReadFile("self-hosting.env.example")
	require.NoError(t, err)
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		for _, secret := range []string{"TOKEN", "KEY", "SECRET", "PASSWORD"} {
			if strings.Contains(k, secret) {
				require.Empty(t, v, "%s must stay empty in the example", k)
			}
		}
	}
}

// spec: S159-1
func TestSelfProfileMutationsAreVisibleInRender(t *testing.T) {
	// Each ineligible profile still renders (Compose does not judge it); factoryd's evidence check
	// (cmd/factoryd TestSelfProfile) then withholds the self queue. The render must show the drift.
	hybrid := renderSelf(t, "FACTORY_AGENT=hybrid")["factoryd"].Environment
	require.Equal(t, "hybrid", hybrid["FACTORY_AGENT"])
	previous := renderSelf(t, "FACTORY_MODEL_PROVIDER=ollama", "FACTORY_MODEL_ID=qwen3.8:27b")["agent-upgrader"].Environment
	require.Equal(t, "ollama", previous["FACTORY_MODEL_PROVIDER"])
	require.Equal(t, "qwen3.8:27b", previous["FACTORY_MODEL_ID"])
	noOTLP := renderSelf(t, "FACTORY_OTEL_GRPC=")["factoryd"].Environment
	require.Empty(t, noOTLP["OTEL_EXPORTER_OTLP_ENDPOINT"])
	token := renderSelf(t, "GITHUB_APP_ID=", "GITHUB_TOKEN=pat-synthetic")["factoryd"].Environment
	require.Empty(t, token["GITHUB_APP_ID"])
}

// spec: S230-4
// spec: S230-5
func TestSelfProfileOverlayChangesOnlyTheAgentToolchain(t *testing.T) {
	agent := func(overlay bool) map[string]any {
		var cfg struct{ Services map[string]map[string]any }
		require.NoError(t, json.Unmarshal(render(t, overlay), &cfg))
		a := cfg.Services["agent-upgrader"]
		require.NotEmpty(t, a)
		// Each render uses its own temp dir, which the build context path carries.
		delete(a["build"].(map[string]any), "context")
		return a
	}
	plain, self := agent(false), agent(true)

	require.Equal(t, "agent", plain["build"].(map[string]any)["target"])
	require.Equal(t, "software-factory/agent-upgrader:local", plain["image"])
	require.Equal(t, []any{"/tmp"}, plain["tmpfs"])

	require.Equal(t, "agent-selfhost", self["build"].(map[string]any)["target"])
	require.Equal(t, "software-factory/agent-upgrader-selfhost:local", self["image"])
	require.Equal(t, []any{"/tmp", "/gotmp:exec,nosuid,nodev,size=1g"}, self["tmpfs"])

	// Everything else (networks, proxy, environment, read-only root, capabilities, security options) is identical.
	for _, a := range []map[string]any{plain, self} {
		delete(a["build"].(map[string]any), "target")
		delete(a, "image")
		delete(a, "tmpfs")
	}
	require.Equal(t, plain, self)
}

// spec: S315-2
// spec: S315-6
func TestFrontierModelDefaultsToOpus(t *testing.T) {
	for _, overlay := range []bool{false, true} {
		for want, extra := range map[string][]string{"claude-opus-5-6": nil, "claude-opus-5-5": {"FACTORY_FRONTIER_MODEL_ID=claude-opus-5-5"}} {
			var cfg struct{ Services map[string]renderedService }
			require.NoError(t, json.Unmarshal(render(t, overlay, extra...), &cfg))
			require.Equal(t, want, cfg.Services["frontier"].Environment["FACTORY_MODEL_ID"], "overlay=%v", overlay)
		}
	}
}

// spec: S243-5
func TestAgentContextSizeReachesTheContainer(t *testing.T) {
	for _, overlay := range []bool{false, true} {
		for want, extra := range map[string][]string{"16384": nil, "32768": {"FACTORY_MODEL_CONTEXT_TOKENS=32768"}} {
			var cfg struct{ Services map[string]renderedService }
			require.NoError(t, json.Unmarshal(render(t, overlay, extra...), &cfg))
			require.Equal(t, want, cfg.Services["agent-upgrader"].Environment["FACTORY_MODEL_CONTEXT_TOKENS"], "overlay=%v", overlay)
		}
	}
}
