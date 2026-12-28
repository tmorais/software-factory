package scripts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// spec: S298-13
func TestAgentTokenIsPrivateReusedAndRemovable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "agent-token")
	run := func(cmd string) string {
		c := exec.Command("bash", "agent-token.sh", cmd)
		c.Env = []string{"PATH=" + os.Getenv("PATH"), "AGENT_TOKEN_FILE=" + file}
		out, err := c.Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}
	digest := run("digest")
	token := run("token")
	require.Len(t, token, 64)
	sum := sha256.Sum256([]byte(token))
	require.Equal(t, hex.EncodeToString(sum[:]), digest)
	require.Equal(t, token, run("token"), "one token per stack")
	info, err := os.Stat(file)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	run("remove")
	require.NoFileExists(t, file)
	require.NotEqual(t, token, run("token"))

	for _, ignore := range []string{"../.gitignore", "../.dockerignore"} {
		b, err := os.ReadFile(ignore)
		require.NoError(t, err)
		require.Contains(t, string(b), "deploy/local/.agent-token\n", ignore)
	}
}

// spec: S298-13
func TestMakeDownRemovesTheAgentToken(t *testing.T) {
	out, err := exec.Command("make", "-n", "-C", "..", "down").CombinedOutput()
	require.NoError(t, err, string(out))
	require.Contains(t, string(out), "scripts/agent-token.sh remove")
}

// spec: S298-13
func TestStackTargetsSupplyTheAgentToken(t *testing.T) {
	for _, target := range []string{"up-app", "up-otel", "up-intake", "run"} {
		out, err := exec.Command("make", "-n", "-C", "..", target).CombinedOutput()
		require.NoError(t, err, string(out))
		require.Contains(t, string(out), `export FACTORY_AGENT_TOKEN="$agent_token" FACTORY_AGENT_TOKEN_SHA256="$agent_digest"`, target)
	}
}
