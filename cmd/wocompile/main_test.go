package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/wocompile"
)

// spec: S70-3
// spec: S49-11
// spec: S114-11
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
	for _, name := range []string{"go", "agents", "compose-demo", "images", "egress", "agent-image"} {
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

// spec: S230-9
func TestMainCheckRequiresAgentImage(t *testing.T) {
	green := func(name, conclusion string) string {
		return `{"name":"` + name + `","status":"completed","conclusion":"` + conclusion + `"}`
	}
	others := []string{green("go", "success"), green("agents", "success"), green("compose-demo", "success"),
		green("images", "success"), green("egress", "success")}
	for _, tc := range []struct{ name, agentImage, want string }{
		{"red", green("agent-image", "failure"), "main check agent-image is not green"},
		{"skipped", green("agent-image", "skipped"), "main check agent-image is not green"},
		{"missing", "", "missing main check agent-image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs := others
			if tc.agentImage != "" {
				runs = append(runs[:len(runs):len(runs)], tc.agentImage)
			}
			data := fmt.Sprintf(`{"total_count":%d,"check_runs":[%s]}`, len(runs), strings.Join(runs, ","))
			require.ErrorContains(t, checkMain([]byte(data)), tc.want)
		})
	}
}

// spec: S230-9
func TestMainCheckSkippedAgentImage(t *testing.T) {
	run := func(name, status, conclusion string) string {
		return `{"name":"` + name + `","status":"` + status + `","conclusion":"` + conclusion + `"}`
	}
	others := []string{run("go", "completed", "success"), run("agents", "completed", "success"),
		run("compose-demo", "completed", "success"), run("images", "completed", "success"), run("egress", "completed", "success")}
	skipped := run("agent-image", "completed", "skipped")
	success := run("agent-image", "completed", "success")
	for _, tc := range []struct {
		name  string
		image []string
		want  string // "" = accepted
	}{
		{"skipped beside success", []string{skipped, success}, ""},
		{"success before skipped", []string{success, skipped}, ""},
		{"skipped alone", []string{skipped, skipped}, "main check agent-image is not green"},
		{"skipped beside success and failure", []string{skipped, success, run("agent-image", "completed", "failure")}, "not green (completed failure)"},
		{"skipped beside success and pending", []string{skipped, success, run("agent-image", "in_progress", "")}, "not green (in_progress"},
		{"skipped beside success and cancelled", []string{skipped, success, run("agent-image", "completed", "cancelled")}, "not green (completed cancelled)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs := append(append([]string{}, others...), tc.image...)
			err := checkMain([]byte(fmt.Sprintf(`{"total_count":%d,"check_runs":[%s]}`, len(runs), strings.Join(runs, ","))))
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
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

// spec: S114-19
func TestIntentPointerOnDisk(t *testing.T) {
	fakePreflight(t, "success")
	if os.Getenv("GOTMPDIR") != "" {
		t.Setenv("GOCACHE", t.TempDir())
	}
	bin := filepath.Join(t.TempDir(), "wocompile")
	require.NoError(t, exec.Command("go", "build", "-o", bin, ".").Run())
	const spec = "docs/specs/70-wo-compiler.md"
	source, err := os.ReadFile(filepath.Join("../..", spec))
	require.NoError(t, err)
	for _, class := range []string{"feature", "refactor"} {
		t.Run(class, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "docs/specs"), 0755))
			require.NoError(t, os.WriteFile(filepath.Join(root, spec), source, 0600))
			issue := filepath.Join(root, "issue.json")
			require.NoError(t, os.WriteFile(issue, []byte(`{"number":70,"title":"Compile","labels":[{"name":"`+class+`"}],"state":"OPEN"}`), 0600))
			compile := func() ([]byte, error) {
				return exec.Command(bin, "-root", root, "-issue", "70", "-issue-file", issue,
					"-spec", spec, "-id", "wo-2026-000070").Output()
			}
			out, err := compile()
			require.NoError(t, err)
			var wo struct {
				IntentRef string `json:"intent_ref"`
			}
			require.NoError(t, json.Unmarshal(out, &wo))
			require.Equal(t, "aidlc/spaces/factory/intents/70-wo-compiler", wo.IntentRef)
			ptr := filepath.Join(root, wo.IntentRef, "README.md")
			body, err := os.ReadFile(ptr)
			require.NoError(t, err)
			require.Contains(t, string(body), "#70")
			require.Contains(t, string(body), spec)
			invalid := []byte("- Issue: #70\n- Spec: [" + spec + "](../../../../../docs/specs/49-self-hosting.md)\n")
			require.NoError(t, os.WriteFile(ptr, invalid, 0600))
			out, err = compile()
			require.Error(t, err)
			require.Empty(t, out)
			after, err := os.ReadFile(ptr)
			require.NoError(t, err)
			require.Equal(t, invalid, after)
		})
	}
}
