package workorder

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// ErrNotFound is returned when a Work Order does not exist.
var ErrNotFound = errors.New("work order not found")

// ErrSlotBusy is returned when a Work Order targets a repo that allows one active Work Order
// at a time (the factory's own repo, ADR-0025) and another one still holds the slot.
var ErrSlotBusy = errors.New("self-hosting slot is held by an active work order")

// ErrConflict is returned when a Work Order ID already exists.
var ErrConflict = errors.New("work order already exists")

// Record is a stored Work Order plus its control-plane status.
type Record struct {
	WorkOrder WorkOrder `json:"work_order"`
	Status    Status    `json:"status"`
	RunID     string    `json:"run_id,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store persists Work Orders. Production target: DynamoDB in factory-control.
type Store interface {
	Create(ctx context.Context, wo WorkOrder) (Record, error)
	Get(ctx context.Context, id string) (Record, error)
	SetStatus(ctx context.Context, id string, s Status, runID string) error
	// List returns records matching f, newest update first (ties broken by
	// ID, descending), at most f.EffectiveLimit() of them.
	List(ctx context.Context, f ListFilter) ([]Record, error)
}

// List page sizes. Stores clamp to MaxListLimit so no caller can ask for an unbounded scan.
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
)

// ListCursor is the keyset position after which a List page starts: the
// UpdatedAt and ID of the last record of the previous page.
type ListCursor struct {
	UpdatedAt time.Time
	ID        string
}

// ListFilter narrows and pages Store.List. Zero fields do not filter.
type ListFilter struct {
	Status    Status
	WorkClass WorkClass
	Repo      string    // target.repo, owner/name
	Since     time.Time // UpdatedAt >= Since
	Limit     int       // <= 0 means DefaultListLimit; above MaxListLimit is clamped
	After     *ListCursor
}

// EffectiveLimit is the page size a store must honor.
func (f ListFilter) EffectiveLimit() int {
	switch {
	case f.Limit <= 0:
		return DefaultListLimit
	case f.Limit > MaxListLimit:
		return MaxListLimit
	}
	return f.Limit
}

// Match reports whether r passes the filter and lies after the cursor.
func (f ListFilter) Match(r Record) bool {
	if f.Status != "" && r.Status != f.Status {
		return false
	}
	if f.WorkClass != "" && r.WorkOrder.WorkClass != f.WorkClass {
		return false
	}
	if f.Repo != "" && r.WorkOrder.Target.Repo != f.Repo {
		return false
	}
	if !f.Since.IsZero() && r.UpdatedAt.Before(f.Since) {
		return false
	}
	if c := f.After; c != nil {
		// Newest first: "after" means strictly older, or same instant with a smaller ID.
		if r.UpdatedAt.After(c.UpdatedAt) || (r.UpdatedAt.Equal(c.UpdatedAt) && r.WorkOrder.ID >= c.ID) {
			return false
		}
	}
	return true
}

// MemoryStore is an in-process Store for local runs and tests.
type MemoryStore struct {
	mu   sync.RWMutex
	recs map[string]Record
	now  func() time.Time
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{recs: map[string]Record{}, now: time.Now}
}

func (m *MemoryStore) Create(_ context.Context, wo WorkOrder) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.recs[wo.ID]; ok {
		return Record{}, ErrConflict
	}
	r := Record{WorkOrder: wo, Status: StatusAccepted, UpdatedAt: m.now()}
	m.recs[wo.ID] = r
	return r, nil
}

func (m *MemoryStore) Get(_ context.Context, id string) (Record, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.recs[id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return r, nil
}

func (m *MemoryStore) SetStatus(_ context.Context, id string, s Status, runID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.recs[id]
	if !ok {
		return ErrNotFound
	}
	r.Status = r.Status.Advance(s)
	if runID != "" {
		r.RunID = runID
	}
	r.UpdatedAt = m.now()
	m.recs[id] = r
	return nil
}

func (m *MemoryStore) List(_ context.Context, f ListFilter) ([]Record, error) {
	m.mu.RLock()
	out := make([]Record, 0, len(m.recs))
	for _, r := range m.recs {
		if f.Match(r) {
			out = append(out, r)
		}
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].WorkOrder.ID > out[j].WorkOrder.ID
	})
	if n := f.EffectiveLimit(); len(out) > n {
		out = out[:n]
	}
	return out, nil
}
