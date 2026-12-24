package lander

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// pgLocker returns a PGLocker on its own pool of maxConns, standing in for one factoryd.
func pgLocker(t *testing.T, maxConns int32, appName string) *PGLocker {
	t.Helper()
	dsn := os.Getenv("FACTORY_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("FACTORY_TEST_PG_DSN not set; run `make test-pg`")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.MaxConns = maxConns
	if appName != "" {
		cfg.ConnConfig.RuntimeParams["application_name"] = appName
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close) // registered first, so it runs after the releases registered by the test
	return &PGLocker{Pool: pool, Poll: 5 * time.Millisecond}
}

// acquireWithin acquires key or fails the test.
func acquireWithin(t *testing.T, l *PGLocker, key string, d time.Duration) func() {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	release, err := l.Acquire(ctx, key)
	require.NoError(t, err, "acquire %s", key)
	return release
}

func requireNoneAcquired(t *testing.T, l *PGLocker) {
	t.Helper()
	require.Eventually(t, func() bool { return l.Pool.Stat().AcquiredConns() == 0 },
		5*time.Second, 5*time.Millisecond, "connections stayed acquired")
}

// spec: S291-1
func TestPGLockerWaitersDoNotBlockOtherRepos(t *testing.T) {
	l := pgLocker(t, 4, "")
	holder := acquireWithin(t, l, "s291-1/a", 5*time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	t.Cleanup(func() { cancel(); holder(); wg.Wait() })
	for range 3 {
		wg.Go(func() {
			if release, err := l.Acquire(ctx, "s291-1/a"); err == nil {
				release()
			}
		})
	}
	require.Eventually(t, func() bool { return l.Pool.Stat().AcquireCount() >= 4 },
		5*time.Second, 5*time.Millisecond, "waiters never tried the slot")

	acquireWithin(t, l, "s291-1/b", 3*time.Second)()
}

// spec: S291-2
func TestPGLockerCancelledWaiterHoldsNothing(t *testing.T) {
	holding, waiting := pgLocker(t, 4, ""), pgLocker(t, 4, "")
	release := acquireWithin(t, holding, "s291-2/a", 5*time.Second)
	t.Cleanup(release)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() {
		_, err := waiting.Acquire(ctx, "s291-2/a")
		done <- err
	}()
	require.Eventually(t, func() bool { return waiting.Pool.Stat().AcquireCount() >= 2 },
		5*time.Second, time.Millisecond)
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled waiter did not return")
	}
	requireNoneAcquired(t, waiting)

	release()
	acquireWithin(t, waiting, "s291-2/a", 5*time.Second)()
}

// Cancellation can land between Postgres granting the lock and the client reading the answer.
//
// spec: S291-2
func TestPGLockerCancellationNeverLeaksTheLock(t *testing.T) {
	l, other := pgLocker(t, 2, ""), pgLocker(t, 2, "")
	for i := range 200 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i)*25*time.Microsecond)
		release, err := l.Acquire(ctx, "s291-2/race")
		cancel()
		if err == nil {
			release()
		}
		acquireWithin(t, other, "s291-2/race", 5*time.Second)()
	}
	requireNoneAcquired(t, l)
}

// spec: S291-3
func TestPGLockerOneHolderPerRepoUnderContention(t *testing.T) {
	lockers := []*PGLocker{pgLocker(t, 2, ""), pgLocker(t, 2, "")}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var holders, overlaps atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := range 6 {
		wg.Go(func() {
			for range 5 {
				release, err := lockers[i%2].Acquire(ctx, "s291-3/a")
				if err != nil {
					errs <- err
					return
				}
				if holders.Add(1) != 1 {
					overlaps.Add(1)
				}
				time.Sleep(time.Millisecond)
				holders.Add(-1)
				release()
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Zero(t, overlaps.Load(), "two holders of one repo")
}

// spec: S291-4
func TestPGLockerTerminatedHolderFreesSlot(t *testing.T) {
	app := fmt.Sprintf("s291-4-%d", time.Now().UnixNano())
	crashed, waiting := pgLocker(t, 2, app), pgLocker(t, 2, "")
	release := acquireWithin(t, crashed, "s291-4/a", 5*time.Second)
	t.Cleanup(release)

	var killed int
	require.NoError(t, waiting.Pool.QueryRow(context.Background(),
		`SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE application_name = $1`, app).Scan(&killed))
	require.Equal(t, 1, killed)

	acquireWithin(t, waiting, "s291-4/a", 5*time.Second)()
	release()
	requireNoneAcquired(t, crashed)
}

// spec: S291-5
func TestPGLockerFullPoolNamesTheLimit(t *testing.T) {
	l := pgLocker(t, 2, "")
	t.Cleanup(acquireWithin(t, l, "s291-5/a", 5*time.Second))
	t.Cleanup(acquireWithin(t, l, "s291-5/b", 5*time.Second))

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := l.Acquire(ctx, "s291-5/c")
	require.ErrorContains(t, err, "all 2 lock pool connections")
	require.ErrorContains(t, err, "pool_max_conns")
	require.NotErrorIs(t, err, context.DeadlineExceeded)

	_, err = (&Lander{Locker: l, SlotTimeout: 50 * time.Millisecond}).acquire(context.Background(), "s291-5/c")
	require.ErrorContains(t, err, "pool_max_conns", "Lander must not replace it with its slot timeout")

	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	_, err = l.Acquire(cctx, "s291-5/c")
	require.ErrorIs(t, err, context.Canceled)
}
