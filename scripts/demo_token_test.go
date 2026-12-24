package scripts_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func demoTokenCmd(t *testing.T, env []string, arg string) (string, error) {
	t.Helper()
	cmd := exec.Command("scripts/demo-token.sh", arg)
	cmd.Dir = ".."
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func sha(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func TestDemoToken(t *testing.T) { // spec: S320-8
	dir := t.TempDir()
	file, envFile := filepath.Join(dir, "token"), filepath.Join(dir, "env")
	env := []string{"DEMO_TOKEN_FILE=" + file, "DEMO_ENV_FILE=" + envFile}
	require.NoError(t, os.WriteFile(envFile, []byte("FACTORY_DECISION_OWNER_SHA256=\n"), 0o600))

	_, err := demoTokenCmd(t, env, "header")
	require.Error(t, err, "reading never creates a token")
	require.NoFileExists(t, file)

	digest, err := demoTokenCmd(t, env, "digest")
	require.NoError(t, err)
	info, err := os.Stat(file)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	token := strings.TrimSpace(string(raw))
	require.Len(t, token, 64)
	require.Equal(t, sha(token), digest)

	again, err := demoTokenCmd(t, env, "digest")
	require.NoError(t, err)
	require.Equal(t, digest, again, "one token per stack")
	header, err := demoTokenCmd(t, env, "header")
	require.NoError(t, err)
	require.Equal(t, "Authorization: Bearer "+token, header)

	_, err = demoTokenCmd(t, env, "remove")
	require.NoError(t, err)
	require.NoFileExists(t, file)

	configured := sha("configured")
	require.NoError(t, os.WriteFile(envFile, []byte("FACTORY_DECISION_OWNER_SHA256="+configured+"\n"), 0o600))
	got, err := demoTokenCmd(t, env, "digest")
	require.NoError(t, err)
	require.Equal(t, configured, got)
	require.NoFileExists(t, file)

	fromShell := sha("shell")
	got, err = demoTokenCmd(t, append(env, "FACTORY_DECISION_OWNER_SHA256="+fromShell), "digest")
	require.NoError(t, err)
	require.Equal(t, fromShell, got)
}

func TestDemoTokenFileIsIgnored(t *testing.T) { // spec: S320-8
	for _, path := range []string{"../.gitignore", "../.dockerignore"} {
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Contains(t, strings.Split(string(b), "\n"), "deploy/local/.demo-token", path)
	}
}

func TestOnlyFactorydReceivesDigests(t *testing.T) { // spec: S320-8
	files, err := filepath.Glob("../deploy/local/docker-compose*.yml")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, path := range files {
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		var doc struct {
			Services map[string]map[string]any `yaml:"services"`
		}
		require.NoError(t, yaml.Unmarshal(b, &doc), path)
		for name, service := range doc.Services {
			out, err := yaml.Marshal(service)
			require.NoError(t, err)
			require.NotContains(t, string(out), "demo-token", "%s %s", path, name)
			require.NotContains(t, service, "env_file", "%s %s", path, name)
			if name != "factoryd" {
				require.NotContains(t, string(out), "FACTORY_DECISION_", "%s %s", path, name)
			}
		}
	}
}
