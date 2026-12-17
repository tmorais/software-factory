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
