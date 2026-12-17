package main

import (
	"os"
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
