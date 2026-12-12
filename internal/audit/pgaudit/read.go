package pgaudit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tmorais/software-factory/internal/playbook"
)

// MaxEvents bounds one EventsFor read (Factory Console, ADR-0015).
const MaxEvents = 500

// EventsFor returns the events of one Work Order in chain order (oldest first), at most MaxEvents.
// Read-only: the console never writes to the chain.
func (s *Sink) EventsFor(ctx context.Context, workOrderID string) ([]playbook.AuditEvent, error) {
	rows, err := s.pool.Query(ctx, `SELECT event FROM audit_events WHERE work_order_id = $1 ORDER BY seq LIMIT $2`,
		workOrderID, MaxEvents)
	if err != nil {
		return nil, fmt.Errorf("pgaudit: events %s: %w", workOrderID, err)
	}
	defer rows.Close()
	out := []playbook.AuditEvent{}
	for rows.Next() {
		var doc string
		if err := rows.Scan(&doc); err != nil {
			return nil, fmt.Errorf("pgaudit: events scan: %w", err)
		}
		var ev playbook.AuditEvent
		if err := json.Unmarshal([]byte(doc), &ev); err != nil {
			return nil, fmt.Errorf("pgaudit: events decode: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
