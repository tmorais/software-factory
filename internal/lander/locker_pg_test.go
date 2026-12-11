package lander

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// Two PGLockers on separate pools stand in for two factoryd processes.
func TestPGLockerSerializesAcrossPools(t *testing.T) {
	dsn := os.Getenv("FACTORY_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("FACTORY_TEST_PG_DSN not set; run `make test-pg`")
	}
	ctx := context.Background()
	open := func() *PGLocker {
		pool, err := pgxpool.New(ctx, dsn)
		require.NoError(t, err)
		t.Cleanup(pool.Close)
		return &PGLocker{Pool: pool, Poll: 5 * time.Millisecond}
	}
	a, b := open(), open()

	rel, err := a.Acquire(ctx, "o/Repo")
	require.NoError(t, err)

	tctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_, err = b.Acquire(tctx, "o/repo") // same repo, other process, case-insensitive
	require.ErrorIs(t, err, context.DeadlineExceeded)

	other, err := b.Acquire(ctx, "o/other") // different repo is free
	require.NoError(t, err)
	other()

	done := make(chan func(), 1)
	go func() {
		r, err := b.Acquire(ctx, "o/repo")
		if err == nil {
			done <- r
		}
	}()
	time.Sleep(30 * time.Millisecond)
	rel()
	select {
	case r := <-done:
		r()
	case <-time.After(5 * time.Second):
		t.Fatal("second locker never got the slot after release")
	}
}
