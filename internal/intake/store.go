package intake

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// Item is one stored document, addressed by partition and ID.
type Item struct {
	Partition, ID string
	Doc           []byte
	// Version is the version that was read; 0 means the item must not exist. Write stores Version+1.
	Version int64
}

// Store is a document store with conditional writes. All state rules live in Service, so every
// implementation behaves alike; intaketest.Run is the contract. Reads see every completed write.
type Store interface {
	// Get returns ErrNotFound for a missing item.
	Get(ctx context.Context, partition, id string) (Item, error)
	// List returns up to limit items of a partition in ID order, after the ID `after` (empty = from
	// the start). Fewer than limit items means there are no more.
	List(ctx context.Context, partition, after string, limit int) ([]Item, error)
	// Write stores all items atomically, or none with ErrConflict when a version does not match
	// or the engine reports a transaction conflict.
	Write(ctx context.Context, items ...Item) error
}

// Memory is the in-process Store for tests and -intake=memory.
type Memory struct {
	mu    sync.Mutex
	items map[[2]string]Item
}

// NewMemory returns an empty store.
func NewMemory() *Memory { return &Memory{items: map[[2]string]Item{}} }

// Get implements Store.
func (m *Memory) Get(_ context.Context, partition, id string) (Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[[2]string{partition, id}]
	if !ok {
		return Item{}, ErrNotFound
	}
	it.Doc = slices.Clone(it.Doc)
	return it, nil
}

// List implements Store.
func (m *Memory) List(_ context.Context, partition, after string, limit int) ([]Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Item
	for _, it := range m.items {
		if it.Partition == partition && (after == "" || it.ID > after) {
			it.Doc = slices.Clone(it.Doc)
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b Item) int { return strings.Compare(a.ID, b.ID) })
	return out[:min(limit, len(out))], nil
}

// Write implements Store.
func (m *Memory) Write(_ context.Context, items ...Item) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range items {
		if m.items[[2]string{it.Partition, it.ID}].Version != it.Version {
			return ErrConflict
		}
	}
	for _, it := range items {
		it.Version++
		it.Doc = slices.Clone(it.Doc)
		m.items[[2]string{it.Partition, it.ID}] = it
	}
	return nil
}
