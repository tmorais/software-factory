package pgaudit_test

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

	"github.com/tmorais/software-factory/internal/audit/pgaudit"
	"github.com/tmorais/software-factory/internal/playbook"
)

// dsnEnv names the Postgres the tests use (`make test-pg`, CI service). Unset: skip.
const dsnEnv = "FACTORY_TEST_PG_DSN"

var schemaSeq atomic.Int64

// fresh creates an empty schema (dropped on cleanup) and returns a pool config
// pinned to it plus an admin connection on the same schema for tampering.
func fresh(t *testing.T) (*pgxpool.Config, *pgx.Conn) {
	t.Helper()
	dsn := os.Getenv(dsnEnv)
	if dsn == "" {
		t.Skipf("%s not set; run `make test-pg`", dsnEnv)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("a_%d_%d_%d", os.Getpid(), time.Now().UnixNano(), schemaSeq.Add(1))
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "SET search_path TO "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(context.Background())
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	return cfg, admin
}

func open(t *testing.T, cfg *pgxpool.Config) *pgaudit.Sink {
	t.Helper()
	s, err := pgaudit.New(context.Background(), cfg.Copy())
	require.NoError(t, err)
	t.Cleanup(s.Close)
	return s
}

func ev(wo, typ string, i int) playbook.AuditEvent {
	return playbook.AuditEvent{
		WorkOrderID: wo, Type: typ, SHA: "sha-" + wo,
		At:    time.Date(2026, 12, 11, 10, 0, i, 0, time.UTC),
		Attrs: map[string]string{"i": fmt.Sprint(i)},
	}
}

func count(t *testing.T, admin *pgx.Conn) int64 {
	t.Helper()
	var n int64
	require.NoError(t, admin.QueryRow(context.Background(), `SELECT count(*) FROM audit_events`).Scan(&n))
	return n
}

func TestPostgresAuditEventsForWorkOrder(t *testing.T) {
	cfg, _ := fresh(t)
	s := open(t, cfg)
	ctx := context.Background()

	got, err := s.EventsFor(ctx, "wo-x")
	require.NoError(t, err)
	require.Empty(t, got)

	require.NoError(t, s.Emit(ctx, ev("wo-x", "first", 0)))
	require.NoError(t, s.Emit(ctx, ev("wo-y", "other", 1)))
	require.NoError(t, s.Emit(ctx, ev("wo-x", "second", 2)))

	got, err = s.EventsFor(ctx, "wo-x")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "first", got[0].Type)
	require.Equal(t, ev("wo-x", "second", 2), got[1])
}

func requireIntact(t *testing.T, s *pgaudit.Sink, rows int64) pgaudit.Report {
	t.Helper()
	rep, err := s.Verify(context.Background())
	require.NoError(t, err)
	require.Nil(t, rep.Broken)
	require.Equal(t, rows, rep.Rows)
	require.Equal(t, rows, rep.HeadSeq)
	return rep
}

func TestPostgresAuditAppendAndVerify(t *testing.T) {
	cfg, admin := fresh(t)
	s := open(t, cfg)
	ctx := context.Background()

	rep := requireIntact(t, s, 0)
	require.Equal(t, pgaudit.GenesisHash, rep.HeadHash)

	for i := range 3 {
		require.NoError(t, s.Emit(ctx, ev("wo-a", "step", i)))
	}
	rep = requireIntact(t, s, 3)

	// The stored event is exactly the canonical AuditEvent JSON, and the hash is
	// reproducible in SQL (the documented psql one-liner).
	var stored, woID, typ string
	var sqlOK bool
	require.NoError(t, admin.QueryRow(ctx, `SELECT event, work_order_id, type,
		hash = encode(sha256(convert_to(prev_hash || event, 'UTF8')), 'hex')
		FROM audit_events WHERE seq = 3`).Scan(&stored, &woID, &typ, &sqlOK))
	want, err := pgaudit.Canonical(ev("wo-a", "step", 2))
	require.NoError(t, err)
	require.Equal(t, string(want), stored)
	require.Equal(t, "wo-a", woID)
	require.Equal(t, "step", typ)
	require.True(t, sqlOK)
	require.Equal(t, pgaudit.LinkHash(mustHash(t, admin, 2), want), rep.HeadHash)
}

func mustHash(t *testing.T, admin *pgx.Conn, seq int64) string {
	t.Helper()
	var h string
	require.NoError(t, admin.QueryRow(context.Background(), `SELECT hash FROM audit_events WHERE seq = $1`, seq).Scan(&h))
	return h
}

// TestPostgresAuditIdempotent: EmitAudit is retried without limit, so the same
// event must land once, also when retried after later events were appended.
func TestPostgresAuditIdempotent(t *testing.T) {
	cfg, admin := fresh(t)
	s := open(t, cfg)
	ctx := context.Background()

	first := ev("wo-a", "workorder.started", 1)
	require.NoError(t, s.Emit(ctx, first))
	require.NoError(t, s.Emit(ctx, first))
	require.EqualValues(t, 1, count(t, admin))

	require.NoError(t, s.Emit(ctx, ev("wo-a", "agent.completed", 2)))
	retried := first
	retried.At = first.At.In(time.FixedZone("X", 5*3600)) // same instant after a JSON round trip
	retried.Attrs = map[string]string{"i": "1"}
	require.NoError(t, s.Emit(ctx, retried))
	require.EqualValues(t, 2, count(t, admin))

	// Same type and SHA at a different time is a distinct event.
	require.NoError(t, s.Emit(ctx, ev("wo-a", "workorder.started", 3)))
	requireIntact(t, s, 3)
}

func TestPostgresAuditConcurrentAppends(t *testing.T) {
	cfg, admin := fresh(t)
	ctx := context.Background()
	const writers, each = 4, 15
	errs := make(chan error, writers*each)
	for w := range writers {
		s := open(t, cfg) // separate pools, like separate worker processes
		go func() {
			for i := range each {
				errs <- s.Emit(ctx, ev(fmt.Sprintf("wo-%d", w), "step", i))
			}
		}()
	}
	for range writers * each {
		require.NoError(t, <-errs)
	}
	require.EqualValues(t, writers*each, count(t, admin))
	requireIntact(t, open(t, cfg), writers*each)
}

func TestPostgresAuditAppendOnly(t *testing.T) {
	cfg, admin := fresh(t)
	s := open(t, cfg)
	ctx := context.Background()
	require.NoError(t, s.Emit(ctx, ev("wo-a", "step", 1)))

	for _, stmt := range []string{
		`UPDATE audit_events SET event = '{}' WHERE seq = 1`,
		`DELETE FROM audit_events WHERE seq = 1`,
		`TRUNCATE audit_events`,
	} {
		_, err := admin.Exec(ctx, stmt)
		require.ErrorContains(t, err, "append-only", stmt)
	}
	// ENABLE ALWAYS: replica mode does not bypass the guard.
	_, err := admin.Exec(ctx, `SET session_replication_role = replica`)
	require.NoError(t, err)
	_, err = admin.Exec(ctx, `DELETE FROM audit_events`)
	require.ErrorContains(t, err, "append-only")
	_, err = admin.Exec(ctx, `SET session_replication_role = origin`)
	require.NoError(t, err)

	requireIntact(t, s, 1)
}

// TestPostgresAuditTamperDetected disables the guard (as the table owner could)
// and edits rows: Verify must name the first broken seq.
func TestPostgresAuditTamperDetected(t *testing.T) {
	tests := []struct {
		name    string
		sql     string
		wantSeq int64
		reason  string
	}{
		{"event edited", `UPDATE audit_events SET event = replace(event, '"i":"3"', '"i":"9"') WHERE seq = 3`, 3, "does not match sha256(prev_hash || event)"},
		{"hash edited", `UPDATE audit_events SET hash = repeat('f', 64) WHERE seq = 2`, 2, "does not match sha256(prev_hash || event)"},
		{"row rewritten consistently", `UPDATE audit_events SET event = '{"forged":true}',
			event_id = encode(sha256('{"forged":true}'), 'hex'),
			hash = encode(sha256(convert_to(prev_hash || '{"forged":true}', 'UTF8')), 'hex') WHERE seq = 3`, 4, "prev_hash"},
		{"middle row deleted", `DELETE FROM audit_events WHERE seq = 3`, 4, "sequence gap"},
		{"forged row appended", `INSERT INTO audit_events (seq, event_id, event, prev_hash, hash)
			VALUES (6, 'x', '{}', repeat('0', 64), 'y')`, 6, "prev_hash"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, admin := fresh(t)
			s := open(t, cfg)
			ctx := context.Background()
			for i := 1; i <= 5; i++ {
				require.NoError(t, s.Emit(ctx, ev("wo-a", "step", i)))
			}
			requireIntact(t, s, 5)

			_, err := admin.Exec(ctx, `ALTER TABLE audit_events DISABLE TRIGGER USER`)
			require.NoError(t, err)
			_, err = admin.Exec(ctx, tc.sql)
			require.NoError(t, err)

			rep, err := s.Verify(ctx)
			require.NoError(t, err)
			require.NotNil(t, rep.Broken)
			require.Equal(t, tc.wantSeq, rep.Broken.Seq, rep.Broken.Reason)
			require.Contains(t, rep.Broken.Reason, tc.reason)
		})
	}
}

// TestPostgresAuditMigrationsIdempotent: reopening keeps the chain and appends to it.
func TestPostgresAuditMigrationsIdempotent(t *testing.T) {
	cfg, _ := fresh(t)
	ctx := context.Background()
	first := open(t, cfg)
	require.NoError(t, first.Emit(ctx, ev("wo-a", "step", 1)))
	first.Close()

	second := open(t, cfg)
	require.NoError(t, second.Emit(ctx, ev("wo-a", "step", 2)))
	requireIntact(t, second, 2)
}
