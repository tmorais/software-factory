package pgstore_test

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/internal/workorder/pgstore"
	"github.com/tmorais/software-factory/internal/workorder/storetest"
)

// dsnEnv names the Postgres the tests use (`make test-pg`, CI service). Unset: skip.
const dsnEnv = "FACTORY_TEST_PG_DSN"

var schemaSeq atomic.Int64

// freshSchema creates an empty schema, drops it on cleanup, and returns a
// pool config pinned to it, so every test starts from zero migrations.
func freshSchema(t *testing.T) *pgxpool.Config {
	t.Helper()
	dsn := os.Getenv(dsnEnv)
	if dsn == "" {
		t.Skipf("%s not set; run `make test-pg`", dsnEnv)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("t_%d_%d_%d", os.Getpid(), time.Now().UnixNano(), schemaSeq.Add(1))
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(context.Background())
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	return cfg
}

func open(t *testing.T, cfg *pgxpool.Config) *pgstore.Store {
	t.Helper()
	s, err := pgstore.New(context.Background(), cfg.Copy())
	require.NoError(t, err)
	t.Cleanup(s.Close)
	return s
}

func TestPostgresStoreContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) workorder.Store { return open(t, freshSchema(t)) })
}

// TestMigrationsIdempotent reopens the same schema: migrations must not
// re-apply, and records written before survive (factoryd restart).
func TestMigrationsIdempotent(t *testing.T) {
	cfg := freshSchema(t)
	ctx := context.Background()
	first := open(t, cfg)
	_, err := first.Create(ctx, storetest.Fixture("wo-keep"))
	require.NoError(t, err)
	require.NoError(t, first.SetStatus(ctx, "wo-keep", workorder.StatusLanded, "run-9"))
	first.Close()

	second := open(t, cfg)
	got, err := second.Get(ctx, "wo-keep")
	require.NoError(t, err)
	require.Equal(t, workorder.StatusLanded, got.Status)
	require.Equal(t, "run-9", got.RunID)
	require.Equal(t, storetest.Fixture("wo-keep"), got.WorkOrder)
}

// TestConcurrentOpen starts several stores on one empty schema at once, like
// the API and worker deployments starting together.
func TestConcurrentOpen(t *testing.T) {
	cfg := freshSchema(t)
	errs := make(chan error, 4)
	for range 4 {
		go func() {
			s, err := pgstore.New(context.Background(), cfg.Copy())
			if err == nil {
				s.Close()
			}
			errs <- err
		}()
	}
	for range 4 {
		require.NoError(t, <-errs)
	}
}

func TestOpenFailsOnBadDSN(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := pgstore.Open(ctx, "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	require.Error(t, err)
}
