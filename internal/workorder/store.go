package workorder

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrNotFound is returned when a Work Order does not exist.
var ErrNotFound = errors.New("work order not found")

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
	r.Status = s
	if runID != "" {
		r.RunID = runID
	}
	r.UpdatedAt = m.now()
	m.recs[id] = r
	return nil
}
