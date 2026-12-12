package pgstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tmorais/software-factory/internal/workorder"
)

// List returns records newest update first with keyset paging (ADR-0015). Filters on class and
// repo read the stored JSON document.
func (s *Store) List(ctx context.Context, f workorder.ListFilter) ([]workorder.Record, error) {
	q := `SELECT work_order, status, run_id, updated_at FROM work_orders WHERE true`
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if f.Status != "" {
		q += " AND status = " + arg(string(f.Status))
	}
	if f.WorkClass != "" {
		q += " AND work_order->>'work_class' = " + arg(string(f.WorkClass))
	}
	if f.Repo != "" {
		q += " AND work_order->'target'->>'repo' = " + arg(f.Repo)
	}
	if !f.Since.IsZero() {
		q += " AND updated_at >= " + arg(f.Since.UTC())
	}
	if c := f.After; c != nil {
		q += " AND (updated_at, id) < (" + arg(c.UpdatedAt.UTC()) + ", " + arg(c.ID) + ")"
	}
	q += " ORDER BY updated_at DESC, id DESC LIMIT " + arg(f.EffectiveLimit())
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pgstore: list: %w", err)
	}
	defer rows.Close()
	out := []workorder.Record{}
	for rows.Next() {
		var (
			doc    []byte
			status string
			r      workorder.Record
		)
		if err := rows.Scan(&doc, &status, &r.RunID, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("pgstore: list scan: %w", err)
		}
		if err := json.Unmarshal(doc, &r.WorkOrder); err != nil {
			return nil, fmt.Errorf("pgstore: list decode: %w", err)
		}
		r.Status = workorder.Status(status)
		r.UpdatedAt = r.UpdatedAt.UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pgstore: list: %w", err)
	}
	return out, nil
}
