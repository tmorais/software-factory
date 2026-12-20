// Package pgstore is the Postgres workorder.Store for the local profile
// (local-profile step 7, ADR-0014, ADR-0016). It is the only package that
// imports pgx. The aws profile targets DynamoDB behind the same interface.
package pgstore

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tmorais/software-factory/internal/workorder"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrationLock is the pg_advisory_xact_lock key that serializes migrations
// across processes (API and worker may start at the same time).
const migrationLock int64 = 0x5f_666163_746f7279 // "_factory"

// selfSlotIndex is the partial unique index in 0003_self_active.sql that admits one active Work
// Order for the factory's own repo across every API instance.
const selfSlotIndex = "work_orders_self_active"

// Store is a workorder.Store backed by Postgres.
type Store struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

var _ workorder.Store = (*Store)(nil)

// Open connects to dsn, checks the connection and applies migrations.
func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("pgstore: parse dsn: %w", err)
	}
	return New(ctx, cfg)
}

// New is Open with a parsed config (tests use it to pin search_path).
func New(ctx context.Context, cfg *pgxpool.Config) (*Store, error) {
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pgstore: pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pgstore: ping: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool, now: time.Now}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// migrate applies every embedded migration not yet recorded, in name order,
// inside one transaction under an advisory lock. Safe to run on every start.
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("pgstore: list migrations: %w", err)
	}
	sort.Strings(names)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return fmt.Errorf("pgstore: migration lock: %w", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version    text        PRIMARY KEY,
			applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return fmt.Errorf("pgstore: schema_migrations: %w", err)
		}
		for _, name := range names {
			var done bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&done); err != nil {
				return fmt.Errorf("pgstore: check %s: %w", name, err)
			}
			if done {
				continue
			}
			sql, err := migrations.ReadFile(name)
			if err != nil {
				return fmt.Errorf("pgstore: read %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("pgstore: apply %s: %w", name, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
				return fmt.Errorf("pgstore: record %s: %w", name, err)
			}
		}
		return nil
	})
}

// stamp is the store clock at Postgres precision, so Create returns exactly
// what a later Get reads back.
func (s *Store) stamp() time.Time { return s.now().UTC().Truncate(time.Microsecond) }

// Create inserts wo with status accepted, or returns workorder.ErrConflict if
// the ID exists (the existing record is left untouched).
func (s *Store) Create(ctx context.Context, wo workorder.WorkOrder) (workorder.Record, error) {
	doc, err := json.Marshal(wo)
	if err != nil {
		return workorder.Record{}, fmt.Errorf("pgstore: encode %s: %w", wo.ID, err)
	}
	r := workorder.Record{WorkOrder: wo, Status: workorder.StatusAccepted, UpdatedAt: s.stamp()}
	tag, err := s.pool.Exec(ctx, `INSERT INTO work_orders (id, work_order, status, run_id, updated_at)
		VALUES ($1, $2, $3, '', $4) ON CONFLICT (id) DO NOTHING`,
		wo.ID, doc, string(r.Status), r.UpdatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == selfSlotIndex {
		return workorder.Record{}, workorder.ErrSlotBusy
	}
	if err != nil {
		return workorder.Record{}, fmt.Errorf("pgstore: create %s: %w", wo.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return workorder.Record{}, workorder.ErrConflict
	}
	return r, nil
}

// Get returns the record for id or workorder.ErrNotFound.
func (s *Store) Get(ctx context.Context, id string) (workorder.Record, error) {
	var (
		doc    []byte
		status string
		r      workorder.Record
	)
	err := s.pool.QueryRow(ctx, `SELECT work_order, status, run_id, updated_at FROM work_orders WHERE id = $1`, id).
		Scan(&doc, &status, &r.RunID, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return workorder.Record{}, workorder.ErrNotFound
	}
	if err != nil {
		return workorder.Record{}, fmt.Errorf("pgstore: get %s: %w", id, err)
	}
	if err := json.Unmarshal(doc, &r.WorkOrder); err != nil {
		return workorder.Record{}, fmt.Errorf("pgstore: decode %s: %w", id, err)
	}
	r.Status = workorder.Status(status)
	r.UpdatedAt = r.UpdatedAt.UTC()
	return r, nil
}

// SetStatus updates status (through workorder.Status.Advance: terminal is final and accepted never
// regresses) and, when runID is non-empty, the run ID. Returns workorder.ErrNotFound if id does not
// exist. The terminal list below mirrors Status.Terminal; TestSelfRelease guards the pair.
func (s *Store) SetStatus(ctx context.Context, id string, st workorder.Status, runID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE work_orders
		SET status = CASE WHEN status IN ('landed','halted','failed','rejected','shadow-completed')
				OR ($2 = 'accepted' AND status <> 'accepted') THEN status ELSE $2 END,
			run_id = CASE WHEN $3::text = '' THEN run_id ELSE $3::text END, updated_at = $4
		WHERE id = $1`, id, string(st), runID, s.stamp())
	if err != nil {
		return fmt.Errorf("pgstore: set status %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return workorder.ErrNotFound
	}
	return nil
}
