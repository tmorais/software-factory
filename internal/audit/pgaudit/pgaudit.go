// Package pgaudit is the local-profile playbook.AuditSink (local-profile step 8,
// ADR-0014, P09): an append-only, hash-chained Postgres table. The aws profile
// targets Firehose → S3 Object Lock behind the same interface and event schema.
//
// The chain is global (one sequence for all Work Orders), so there is a single
// head to anchor, and dropping every event of one Work Order still breaks it.
package pgaudit

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tmorais/software-factory/internal/playbook"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	// migrationLock serializes this package's migrations across processes.
	// Own key and own tracking table: independent of pgstore's migrations.
	migrationLock int64 = 0x5f_617564_6974_6d67 // "_auditmg"
	// appendLock serializes appends so each row links to the committed tail.
	appendLock int64 = 0x5f_617564_6974_6170 // "_auditap"
)

// Sink appends audit events to Postgres.
type Sink struct {
	pool *pgxpool.Pool
	Log  *slog.Logger // optional
}

var _ playbook.AuditSink = (*Sink)(nil)

// Open connects to dsn, checks the connection and applies migrations.
func Open(ctx context.Context, dsn string) (*Sink, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("pgaudit: parse dsn: %w", err)
	}
	return New(ctx, cfg)
}

// New is Open with a parsed config (tests use it to pin search_path).
func New(ctx context.Context, cfg *pgxpool.Config) (*Sink, error) {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pgaudit: pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pgaudit: ping: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &Sink{pool: pool}, nil
}

// Close releases the pool.
func (s *Sink) Close() { s.pool.Close() }

func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("pgaudit: list migrations: %w", err)
	}
	sort.Strings(names)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return fmt.Errorf("pgaudit: migration lock: %w", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS audit_schema_migrations (
			version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return fmt.Errorf("pgaudit: audit_schema_migrations: %w", err)
		}
		for _, name := range names {
			var done bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_schema_migrations WHERE version = $1)`, name).Scan(&done); err != nil {
				return fmt.Errorf("pgaudit: check %s: %w", name, err)
			}
			if done {
				continue
			}
			sql, err := migrations.ReadFile(name)
			if err != nil {
				return fmt.Errorf("pgaudit: read %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("pgaudit: apply %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO audit_schema_migrations (version) VALUES ($1)`, name); err != nil {
				return fmt.Errorf("pgaudit: record %s: %w", name, err)
			}
		}
		return nil
	})
}

// Emit appends ev to the chain. It is idempotent: an event already stored
// (same event_id, as on an activity retry after a lost ack) is a no-op.
//
// The transaction stays READ COMMITTED on purpose: each statement after the
// advisory lock sees the previous holder's commit. A REPEATABLE READ snapshot
// would be taken before the lock and read a stale tail.
func (s *Sink) Emit(ctx context.Context, ev playbook.AuditEvent) error {
	doc, err := Canonical(ev)
	if err != nil {
		return err
	}
	id := EventID(doc)
	var seq int64
	var dup bool
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, appendLock); err != nil {
			return fmt.Errorf("pgaudit: append lock: %w", err)
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_events WHERE event_id = $1)`, id).Scan(&dup); err != nil {
			return fmt.Errorf("pgaudit: dedupe: %w", err)
		}
		if dup {
			return nil
		}
		prevSeq, prevHash := int64(0), GenesisHash
		err := tx.QueryRow(ctx, `SELECT seq, hash FROM audit_events ORDER BY seq DESC LIMIT 1`).Scan(&prevSeq, &prevHash)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("pgaudit: read tail: %w", err)
		}
		seq = prevSeq + 1
		if _, err := tx.Exec(ctx, `INSERT INTO audit_events (seq, event_id, event, prev_hash, hash) VALUES ($1, $2, $3, $4, $5)`,
			seq, id, string(doc), prevHash, LinkHash(prevHash, doc)); err != nil {
			return fmt.Errorf("pgaudit: append: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("pgaudit: emit %s %s: %w", ev.WorkOrderID, ev.Type, err)
	}
	if s.Log != nil {
		s.Log.InfoContext(ctx, "audit", "work_order", ev.WorkOrderID, "type", ev.Type, "sha", ev.SHA, "seq", seq, "duplicate", dup)
	}
	return nil
}

// Report is the result of walking the chain.
type Report struct {
	Rows     int64  // rows checked (up to and including the broken one)
	HeadSeq  int64  // last good row
	HeadHash string // hash of the last good row; anchor it externally to detect tail truncation
	Broken   *Break // first broken link, nil if the chain is intact
}

// Break is the first row that does not link to its predecessor.
type Break struct {
	Seq    int64
	Reason string
}

// Verify walks the whole chain in seq order and reports the first broken link.
// An error means the walk itself failed (connection, query), not tampering.
func (s *Sink) Verify(ctx context.Context) (Report, error) {
	rows, err := s.pool.Query(ctx, `SELECT seq, event_id, event, prev_hash, hash FROM audit_events ORDER BY seq`)
	if err != nil {
		return Report{}, fmt.Errorf("pgaudit: verify query: %w", err)
	}
	defer rows.Close()
	rep := Report{HeadHash: GenesisHash}
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Seq, &r.EventID, &r.Event, &r.PrevHash, &r.Hash); err != nil {
			return Report{}, fmt.Errorf("pgaudit: verify scan: %w", err)
		}
		rep.Rows++
		if err := CheckLink(rep.HeadSeq, rep.HeadHash, r); err != nil {
			rep.Broken = &Break{Seq: r.Seq, Reason: err.Error()}
			return rep, nil
		}
		rep.HeadSeq, rep.HeadHash = r.Seq, r.Hash
	}
	if err := rows.Err(); err != nil {
		return Report{}, fmt.Errorf("pgaudit: verify rows: %w", err)
	}
	return rep, nil
}
