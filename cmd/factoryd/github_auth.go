package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/tmorais/software-factory/internal/forge"
)

// githubTokens picks the GitHub credential from the environment (ADR-0014, step 4).
// GitHub App credentials (GITHUB_APP_ID, GITHUB_APP_INSTALLATION_ID, GITHUB_APP_PRIVATE_KEY_FILE)
// win over GITHUB_TOKEN; a partial App configuration is an error rather than a silent fallback.
// Neither set returns (nil, "", nil) so callers keep their "needs credentials" error.
func githubTokens(getenv func(string) string, ghAPI string) (forge.TokenSource, string, error) {
	id, inst, keyFile := getenv("GITHUB_APP_ID"), getenv("GITHUB_APP_INSTALLATION_ID"), getenv("GITHUB_APP_PRIVATE_KEY_FILE")
	if id != "" || inst != "" || keyFile != "" {
		if id == "" || inst == "" || keyFile == "" {
			return nil, "", errors.New("incomplete GitHub App config: need GITHUB_APP_ID, GITHUB_APP_INSTALLATION_ID and GITHUB_APP_PRIVATE_KEY_FILE")
		}
		if err := forge.ValidateAppIDs(id, inst); err != nil {
			return nil, "", err
		}
		pemBytes, err := os.ReadFile(keyFile)
		if err != nil {
			return nil, "", fmt.Errorf("read GITHUB_APP_PRIVATE_KEY_FILE: %w", err)
		}
		key, err := forge.ParseAppKey(pemBytes)
		if err != nil {
			return nil, "", err
		}
		return &forge.AppTokenSource{AppID: forge.CleanID(id), InstallationID: forge.CleanID(inst), Key: key, Base: ghAPI}, "github-app", nil
	}
	if t := getenv("GITHUB_TOKEN"); t != "" {
		return forge.StaticToken(t), "token", nil
	}
	return nil, "", nil
}

const errNeedsGitHub = "GITHUB_TOKEN or GitHub App credentials (GITHUB_APP_ID, GITHUB_APP_INSTALLATION_ID, GITHUB_APP_PRIVATE_KEY_FILE)"
