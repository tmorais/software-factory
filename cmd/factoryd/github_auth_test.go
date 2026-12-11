package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/forge"
)

func writeKey(t *testing.T) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	p := filepath.Join(t.TempDir(), "app.pem")
	require.NoError(t, os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}), 0o600))
	return p
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestGitHubTokensSelection(t *testing.T) {
	key := writeKey(t)
	app := map[string]string{"GITHUB_APP_ID": "1", "GITHUB_APP_INSTALLATION_ID": "2", "GITHUB_APP_PRIVATE_KEY_FILE": key}

	t.Run("neither set", func(t *testing.T) {
		ts, auth, err := githubTokens(env(nil), "")
		require.NoError(t, err)
		require.Nil(t, ts)
		require.Empty(t, auth)
	})
	t.Run("token only", func(t *testing.T) {
		ts, auth, err := githubTokens(env(map[string]string{"GITHUB_TOKEN": "pat"}), "")
		require.NoError(t, err)
		require.Equal(t, "token", auth)
		require.Equal(t, forge.StaticToken("pat"), ts)
	})
	t.Run("app only", func(t *testing.T) {
		ts, auth, err := githubTokens(env(app), "http://x")
		require.NoError(t, err)
		require.Equal(t, "github-app", auth)
		require.IsType(t, &forge.AppTokenSource{}, ts)
	})
	t.Run("app wins over token", func(t *testing.T) {
		m := map[string]string{"GITHUB_TOKEN": "pat"}
		for k, v := range app {
			m[k] = v
		}
		ts, auth, err := githubTokens(env(m), "")
		require.NoError(t, err)
		require.Equal(t, "github-app", auth)
		require.IsType(t, &forge.AppTokenSource{}, ts)
	})
	t.Run("partial app config is an error, not a fallback", func(t *testing.T) {
		_, _, err := githubTokens(env(map[string]string{"GITHUB_APP_ID": "1", "GITHUB_TOKEN": "pat"}), "")
		require.ErrorContains(t, err, "incomplete GitHub App config")
	})
	t.Run("missing key file", func(t *testing.T) {
		_, _, err := githubTokens(env(map[string]string{"GITHUB_APP_ID": "1", "GITHUB_APP_INSTALLATION_ID": "2", "GITHUB_APP_PRIVATE_KEY_FILE": "/nope.pem"}), "")
		require.ErrorContains(t, err, "GITHUB_APP_PRIVATE_KEY_FILE")
	})
}
