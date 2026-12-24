//go:build intake

package aws_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/intake"
	intakeaws "github.com/tmorais/software-factory/internal/intake/aws"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
)

// Run with `make test-intake`. A missing database fails the test; it never skips.
func TestDatabaseStoreContract(t *testing.T) {
	cfg := intakeaws.Config{Endpoint: os.Getenv("FACTORY_TEST_INTAKE_DB_URL"),
		KeyID: os.Getenv("FACTORY_TEST_INTAKE_DB_KEY_ID"), Secret: os.Getenv("FACTORY_TEST_INTAKE_DB_SECRET")}
	require.NotEmpty(t, cfg.Endpoint, "FACTORY_TEST_INTAKE_DB_URL is not set: use `make test-intake`")
	n := 0
	intaketest.Run(t, func(t *testing.T) intake.Store {
		n++
		cfg.Table = fmt.Sprintf("test_%d_%d", time.Now().UnixNano(), n)
		s, err := intakeaws.New(cfg)
		require.NoError(t, err)
		require.NoError(t, s.Ensure(context.Background()))
		return s
	})
}
