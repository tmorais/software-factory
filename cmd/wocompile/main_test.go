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
	issue := filepath.Join(t.TempDir(), "issue.json")
	require.NoError(t, os.WriteFile(issue, []byte(`{"number":70,"title":"Compile","labels":[{"name":"feature"}],"state":"OPEN"}`), 0600))
	cmd := exec.Command("make", "--no-print-directory", "wo-from-spec", "ISSUE=70", "ISSUE_FILE="+issue, "SPEC=docs/specs/70-wo-compiler.md", "WO_ID=wo-2026-000070")
	cmd.Dir = "../.."
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	require.NoError(t, err)
	var wo struct{ ID string }
	require.NoError(t, json.Unmarshal(out, &wo))
	require.Equal(t, "wo-2026-000070", wo.ID)
}
