package lander

import (
	"context"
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
type PGLocker struct {
	Pool *pgxpool.Pool
	Poll time.Duration // retry interval while the slot is taken; default 1s
}

const lockNamespace = "factory-lander:"

// Acquire implements Locker. It polls pg_try_advisory_lock rather than blocking in
// pg_advisory_lock, so ctx cancellation and activity heartbeats keep working while queued.
func (p *PGLocker) Acquire(ctx context.Context, key string) (func(), error) {
	conn, err := p.Pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("lander: lock connection: %w", err)
	}
	name := lockNamespace + strings.ToLower(key)
	poll := p.Poll
	if poll == 0 {
		poll = time.Second
	}
	for {
		var got bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, name).Scan(&got); err != nil {
			conn.Release()
			return nil, fmt.Errorf("lander: advisory lock: %w", err)
		}
		if got {
			var once sync.Once
			return func() {
				once.Do(func() {
					uctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					var ok bool
					if err := conn.QueryRow(uctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, name).Scan(&ok); err != nil || !ok {
						// Unknown lock state: closing the session is the only sure release.
						_ = conn.Hijack().Close(uctx)
						return
					}
					conn.Release()
				})
			}, nil
		}
		select {
		case <-time.After(poll):
		case <-ctx.Done():
			conn.Release()
			return nil, ctx.Err()
		}
	}
}
