package main

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
)

func TestBuildIntakeFailsStartupInsteadOfFallingBack(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	build := func(mode string) error {
		s, err := buildIntake(context.Background(), log, mode, "http://github.invalid", nil, killswitch.Static{})
		require.Equal(t, err == nil && mode != "off", s != nil)
		return err
	}
	t.Setenv("GITHUB_APP_ID", "")
	t.Setenv("GITHUB_APP_INSTALLATION_ID", "")
	t.Setenv("GITHUB_APP_PRIVATE_KEY_FILE", "")
	t.Setenv("GITHUB_TOKEN", "")
	require.NoError(t, build("off"))
	require.ErrorContains(t, build("on"), "unknown -intake")
	require.ErrorContains(t, build("memory"), "GITHUB_TOKEN")

	t.Setenv("GITHUB_TOKEN", "test")
	t.Setenv("FACTORY_INTAKE_TARGETS", "")
	require.NoError(t, build("memory"))

	// spec: S278-16. A real endpoint is refused, whatever credentials the environment holds.
	t.Setenv("FACTORY_INTAKE_DB_URL", "https://dynamodb.us-east-1.amazonaws.com")
	t.Setenv("FACTORY_INTAKE_DB_KEY_ID", "id")
	t.Setenv("FACTORY_INTAKE_DB_SECRET", "secret")
	require.ErrorContains(t, build("dynamodb"), "intake database URL")

	t.Setenv("FACTORY_INTAKE_TARGETS", "tmorais/factory-sandbox, TMorais/Software-Factory")
	require.ErrorContains(t, build("memory"), "own repo")
}
