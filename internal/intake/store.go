package intake

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// Item is one stored document.
type Item struct {
	Key string
	Doc []byte
	// Version is the version that was read; 0 means the key must not exist. Write stores Version+1.
	Version int64
	// Index and Order put the item in a listing. Order is unique within its index; empty Index = unlisted.
	Index, Order string
}

// Store is a document store with conditional writes. All state rules live in Service, so every
// implementation behaves alike; intaketest.Run is the contract.
type Store interface {
	// Get returns ErrNotFound for a missing key.
	Get(ctx context.Context, key string) (Item, error)
	// List returns up to limit items of index, highest Order first, with Order below before
	// (empty = from the top). Fewer than limit items means there are no more.
	List(ctx context.Context, index, before string, limit int) ([]Item, error)
	// Write stores all items atomically, or none with ErrConflict when a version does not match
	// or the engine reports a transaction conflict.
	Write(ctx context.Context, items ...Item) error
}

// Memory is the in-process Store for tests and -intake=memory.
type Memory struct {
	mu    sync.Mutex
	items map[string]Item
}

// NewMemory returns an empty store.
func NewMemory() *Memory { return &Memory{items: map[string]Item{}} }

// Get implements Store.
func (m *Memory) Get(_ context.Context, key string) (Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[key]
	if !ok {
		return Item{}, ErrNotFound
	}
	it.Doc = slices.Clone(it.Doc)
	return it, nil
}

// List implements Store.
func (m *Memory) List(_ context.Context, index, before string, limit int) ([]Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Item
	for _, it := range m.items {
		if it.Index == index && (before == "" || it.Order < before) {
			it.Doc = slices.Clone(it.Doc)
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b Item) int { return strings.Compare(b.Order, a.Order) })
	return out[:min(limit, len(out))], nil
}

// Write implements Store.
func (m *Memory) Write(_ context.Context, items ...Item) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range items {
		if m.items[it.Key].Version != it.Version {
			return ErrConflict
		}
	}
	for _, it := range items {
		it.Version++
		it.Doc = slices.Clone(it.Doc)
		m.items[it.Key] = it
	}
	return nil
}
