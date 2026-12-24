package scripts_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// toolbox is a PATH directory whose commands each record their arguments before doing their work.
type toolbox struct{ dir, args, stdin string }

// newToolbox wraps the named tools. curl and docker are never wrapped here: a test adds its own.
func newToolbox(t *testing.T, tools ...string) toolbox {
	t.Helper()
	logs := t.TempDir()
	b := toolbox{dir: t.TempDir(), args: filepath.Join(logs, "args"), stdin: filepath.Join(logs, "stdin")}
	for _, name := range tools {
		real, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s not installed", name)
		}
		b.add(t, name, fmt.Sprintf("exec '%s' \"$@\"", real))
	}
	return b
}

func (b toolbox) add(t *testing.T, name, body string) {
	t.Helper()
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"%s $*\" >>'%s'\n%s\n", name, b.args, body)
	require.NoError(t, os.WriteFile(filepath.Join(b.dir, name), []byte(script), 0o755))
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)
	return string(b)
}

// makeTarget runs a Make target with only the toolbox on PATH, so nothing can reach a real server or container.
func makeTarget(t *testing.T, b toolbox, env []string, args ...string) (string, error) {
	t.Helper()
	makeBin, err := exec.LookPath("make")
	require.NoError(t, err)
	cmd := exec.Command(makeBin, args...)
	cmd.Dir = ".."
	cmd.Env = append([]string{"PATH=" + b.dir}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

var demoTools = []string{"bash", "sh", "cat", "openssl", "jq", "sed", "tail", "tr", "cut", "rm", "grep"}

func TestDemoTargetsKeepTokenOffCommandLines(t *testing.T) { // spec: S320-8
	for _, tc := range []struct{ target, keychain string }{
		{"demo-create", ""}, {"demo-sandbox", ""}, {"demo-create", "item"},
	} {
		t.Run(tc.target+tc.keychain, func(t *testing.T) {
			b := newToolbox(t, demoTools...)
			// Stands in for curl: keeps what arrives on stdin and sends nothing.
			b.add(t, "curl", fmt.Sprintf("cat >>'%s'\necho '{}'", b.stdin))
			b.add(t, "security", "echo "+demoToken)
			file := filepath.Join(t.TempDir(), "token")
			require.NoError(t, os.WriteFile(file, []byte(demoToken+"\n"), 0o600))

			out, err := makeTarget(t, b, []string{"DEMO_TOKEN_FILE=" + file}, tc.target, "KEYCHAIN="+tc.keychain)
			require.NoError(t, err, out)
			require.Contains(t, read(t, b.stdin), "Authorization: Bearer "+demoToken, "the token was sent")
			args := read(t, b.args)
			require.Contains(t, args, "-XPOST http://127.0.0.1:8080/v1/workorders ")
			require.NotContains(t, args, demoToken)
			require.NotContains(t, out, demoToken)
		})
	}
}

func TestConsoleDemoKeepsTokenOffCommandLines(t *testing.T) { // spec: S320-8
	year := currentYear(t)
	waiting := fmt.Sprintf("wo-%s-980009", year)
	st := newStack(t, map[string]string{waiting: "awaiting-human"})
	b := newToolbox(t, "curl", "jq", "cat", "openssl", "sed", "tail", "tr", "cut", "rm", "grep")
	env := append(st.env, "PATH="+b.dir+":"+strings.TrimPrefix(st.env[len(st.env)-1], "PATH="))

	out, err := demo(t, env, "submit", "2")
	require.NoError(t, err, out)
	out, err = demo(t, env, "decide", waiting, "approve")
	require.NoError(t, err, out)
	require.Len(t, st.api.submitted, 2, "the fake API accepts only the token")
	require.Len(t, st.api.decisions, 1)
	args := read(t, b.args)
	require.Contains(t, args, "-XPOST")
	require.NotContains(t, args, demoToken)
}

func TestReadmeSendsTokenToLoopbackAddress(t *testing.T) { // spec: S320-8
	sends := 0
	for _, line := range strings.Split(read(t, "../README.md"), "\n") {
		if strings.Contains(line, "demo-token.sh header") {
			sends++
			require.Contains(t, line, " http://127.0.0.1:8080/")
		}
	}
	require.Positive(t, sends)
}

func TestDemoTokenReadsEveryAssignmentForm(t *testing.T) { // spec: S320-8
	configured := sha("configured")
	name := "FACTORY_DECISION_OWNER_SHA256"
	for _, tc := range []struct {
		line string
		ok   bool
	}{
		{name + "=" + configured, true},
		{"export " + name + "=" + configured, true},
		{"  " + name + "=" + configured, true},
		{"\texport  " + name + "=\"" + configured + "\"", true},
		{name + "=" + configured + " # owner", true},
		{name + " = " + configured, false},
		{name + ": " + configured, false},
		{"export " + name, false},
		{name + "=not-a-digest", false},
	} {
		t.Run(tc.line, func(t *testing.T) {
			dir := t.TempDir()
			file, envFile := filepath.Join(dir, "token"), filepath.Join(dir, "env")
			require.NoError(t, os.WriteFile(envFile, []byte("# "+name+"=comment\n"+tc.line+"\n"), 0o600))
			got, err := demoTokenCmd(t, []string{"DEMO_TOKEN_FILE=" + file, "DEMO_ENV_FILE=" + envFile}, "digest")
			if tc.ok {
				require.NoError(t, err)
				require.Equal(t, configured, got)
			} else {
				require.Error(t, err)
				require.Empty(t, got)
			}
			require.NoFileExists(t, file, "nothing is generated over a configured digest")
		})
	}
}

func TestStackTargetsStopOnUnreadableDigest(t *testing.T) { // spec: S320-8
	envFile := filepath.Join(t.TempDir(), "env")
	require.NoError(t, os.WriteFile(envFile, []byte("FACTORY_DECISION_OWNER_SHA256=not-a-digest\n"), 0o600))
	for _, target := range []string{"up-app", "up-otel", "run"} {
		t.Run(target, func(t *testing.T) {
			b := newToolbox(t, demoTools...)
			b.add(t, "docker", "exit 0")
			b.add(t, "go", "exit 0")
			out, err := makeTarget(t, b, []string{"DEMO_ENV_FILE=" + envFile, "DEMO_TOKEN_FILE=" + envFile + ".token"}, target)
			require.Error(t, err, out)
			require.NotContains(t, read(t, b.args), "docker compose")
			require.NotContains(t, read(t, b.args), "go run")
		})
	}
}
