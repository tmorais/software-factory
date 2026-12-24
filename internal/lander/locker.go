package lander

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Locker hands out the per-repo landing slot: at most one holder per key at a time.
// Acquire blocks until the slot is free or ctx ends; release must be called exactly once.
type Locker interface {
	Acquire(ctx context.Context, key string) (release func(), err error)
}

// MemLocker serializes within one process. It is correct for a single factoryd worker (the
// default local profile) and not across several; use PGLocker for those.
type MemLocker struct {
	mu    sync.Mutex
	slots map[string]chan struct{}
}

func (m *MemLocker) slot(key string) chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.slots == nil {
		m.slots = map[string]chan struct{}{}
	}
	ch, ok := m.slots[key]
	if !ok {
		ch = make(chan struct{}, 1)
		m.slots[key] = ch
	}
	return ch
}

// Acquire implements Locker.
func (m *MemLocker) Acquire(ctx context.Context, key string) (func(), error) {
	ch := m.slot(strings.ToLower(key))
	select {
	case ch <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-ch }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// PGLocker serializes across every factoryd that shares a Postgres, with a session-level
// advisory lock per repo. The lock lives on a dedicated connection held for the whole land, so
// a crashed worker drops its connection and Postgres frees the slot with no lease to expire
// (a Temporal-side mutex would need heartbeat-based lease recovery).
//
// Only a holder keeps a connection; a waiter takes one for each try and returns it. So one
// process can land on at most Pool.Config().MaxConns repos at once (DSN pool_max_conns).
// Waiters poll, so they do not get the slot in arrival order (spec 291).
type PGLocker struct {
	Pool *pgxpool.Pool
	Poll time.Duration // retry interval while the slot is taken; default 1s
}

const lockNamespace = "factory-lander:"

// Acquire implements Locker. It polls pg_try_advisory_lock rather than blocking in
// pg_advisory_lock, so ctx cancellation and activity heartbeats keep working while queued.
func (p *PGLocker) Acquire(ctx context.Context, key string) (func(), error) {
	name := lockNamespace + strings.ToLower(key)
	poll := p.Poll
	if poll == 0 {
		poll = time.Second
	}
	for {
		release, err := p.try(ctx, name)
		if release != nil || err != nil {
			return release, err
		}
		if err := sleep(ctx, poll); err != nil {
			return nil, err
		}
	}
}

// try makes one attempt at the lock. It returns (nil, nil) when another session holds it, and
// keeps a connection only when it returns a release.
func (p *PGLocker) try(ctx context.Context, name string) (func(), error) {
	conn, err := p.Pool.Acquire(ctx)
	if err != nil {
		if st := p.Pool.Stat(); errors.Is(err, context.DeadlineExceeded) && st.AcquiredConns() >= st.MaxConns() {
			// Not wrapped: Lander would replace a deadline error with its generic slot timeout.
			return nil, fmt.Errorf("lander: all %d lock pool connections stayed in use (each landing holds one); raise pool_max_conns in the Postgres DSN", st.MaxConns())
		}
		return nil, fmt.Errorf("lander: lock connection: %w", err)
	}
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, name).Scan(&got); err != nil {
		closeSession(conn) // the lock may have been granted before the error
		return nil, fmt.Errorf("lander: advisory lock: %w", err)
	}
	if !got {
		conn.Release()
		return nil, nil
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			uctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var ok bool
			if err := conn.QueryRow(uctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, name).Scan(&ok); err != nil || !ok {
				closeSession(conn)
				return
			}
			conn.Release()
		})
	}, nil
}

// closeSession destroys the connection instead of returning it to the pool: when the lock state
// is unknown, ending the session is the only sure release.
func closeSession(conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = conn.Hijack().Close(ctx)
}
