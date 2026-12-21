package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/wocompile"
)

// spec: S70-3
func TestConfigRejectsVerificationOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"verify":"make test"}`), 0600))
	var cfg wocompile.Config
	require.ErrorContains(t, applyConfig(&cfg, path), "unknown field \"verify\"")
}

func TestIssueNumberMismatch(t *testing.T) { // spec: S70-12
	_, err := parseIssue([]byte(`{"number":70}`), 999)
	require.ErrorContains(t, err, "requested issue #999 but received #70")
}

func TestMakeProducesOnlyWorkOrderJSON(t *testing.T) { // spec: S70-1
	fakePreflight(t, "success")
	cmd := compileCommand(t)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	require.NoError(t, err)
	var wo struct{ ID string }
	require.NoError(t, json.Unmarshal(out, &wo))
	require.Equal(t, "wo-2026-000070", wo.ID)
}

// spec: S49-17
// spec: S114-17
// spec: S70-13
func TestMakeRedMain(t *testing.T) {
	fakePreflight(t, "failure")
	cmd := compileCommand(t)
	out, err := cmd.Output()
	require.Errorf(t, err, "emitted %d bytes", len(out))
	require.Empty(t, out)
	require.Contains(t, string(err.(*exec.ExitError).Stderr), "main check go")
}

func fakePreflight(t *testing.T, conclusion string) string {
	t.Helper()
	// Use the Go toolchain's executable scratch space for the fake commands.
	if dir := os.Getenv("GOTMPDIR"); dir != "" {
		t.Setenv("TMPDIR", dir)
	}
	dir := t.TempDir()
	var runs []map[string]string
	for _, name := range []string{"go", "agents", "compose-demo", "images", "egress"} {
		runs = append(runs, map[string]string{"name": name, "status": "completed", "conclusion": conclusion})
	}
	data, err := json.Marshal(map[string]any{"total_count": len(runs), "check_runs": runs})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho '"+string(data)+"'\n"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "curl"), []byte(`#!/bin/sh
echo '{"value":false}'
`), 0700))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir
}

func compileCommand(t *testing.T) *exec.Cmd {
	t.Helper()
	issue := filepath.Join(t.TempDir(), "issue.json")
	require.NoError(t, os.WriteFile(issue, []byte(`{"number":70,"title":"Compile","labels":[{"name":"feature"}],"state":"OPEN"}`), 0600))
	cmd := exec.Command("make", "--no-print-directory", "wo-from-spec", "ISSUE=70", "ISSUE_FILE="+issue, "SPEC=docs/specs/70-wo-compiler.md", "WO_ID=wo-2026-000070")
	cmd.Dir = "../.."
	// go run can execute a cached binary directly. The offline image keeps
	// its normal build cache on noexec /tmp, separate from GOTMPDIR.
	if os.Getenv("GOTMPDIR") != "" {
		cmd.Env = append(os.Environ(), "GOCACHE="+t.TempDir())
	}
	return cmd
}

// spec: S49-17
// spec: S114-17
// spec: S70-13
func TestPreflightRefusals(t *testing.T) {
	for _, tc := range []struct{ name, tool, script, want string }{
		{"global", "curl", `echo '{"value":true}'`, "factory-kill-global is on"},
		{"self", "curl", `case "$*" in
 *factory-kill-self-hosting*) echo '{"value":true}';;
 *) echo '{"value":false}';;
esac`, "factory-kill-self-hosting is on"},
		{"missing value", "curl", "echo '{}'", "unreadable factory-kill-global"},
		{"offline", "curl", "exit 1", "read factory-kill-global"},
		{"github error", "gh", "exit 1", "read main checks"},
		{"malformed", "gh", "echo invalid", "decode main checks"},
		{"missing checks", "gh", "echo '{}'", "missing main check go"},
		{"partial", "gh", `echo '{"total_count":6,"check_runs":[]}'`, "incomplete main checks"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := fakePreflight(t, "success")
			require.NoError(t, os.WriteFile(filepath.Join(dir, tc.tool), []byte("#!/bin/sh\n"+tc.script+"\n"), 0700))
			require.ErrorContains(t, preflight("tmorais/software-factory"), tc.want)
		})
	}
}
