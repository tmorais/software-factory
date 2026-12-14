// Package queueview tracks who holds and who waits for each repo's landing slot, for the read-only
// queue view of the Console (ADR-0015, local-profile step 14). It knows nothing about GitHub: the
// Lander feeds it, the API reads it through Reader.
//
// State is in memory and per process, so it is complete for one factoryd worker (MemLocker) and a
// partial, advisory view when several share a PGLocker. It never decides who lands next.
package queueview

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// Bounds on a snapshot.
const (
	MaxWaiting = 100 // waiters returned per repo
	MaxRepos   = 50  // repos returned
)

// Scope says how far the view reaches.
const Scope = "process"

// Entry is one Work Order in a repo's queue.
type Entry struct {
	WorkOrderID string    `json:"work_order_id"`
	PR          int       `json:"pr"`
	State       string    `json:"state"`              // landing | waiting
	Position    int       `json:"position,omitempty"` // 1-based among waiters; 0 for the holder
	Since       time.Time `json:"since"`              // arrival (waiting) or when the slot was taken (landing)
	WaitMS      int64     `json:"wait_ms,omitempty"`  // waiting: now - arrival
	SlotWaitMS  int64     `json:"slot_wait_ms,omitempty"`
	HeldMS      int64     `json:"held_ms,omitempty"` // landing: now - slot taken
}

// RepoQueue is one repo's slot.
type RepoQueue struct {
	Repo         string  `json:"repo"`
	Holder       *Entry  `json:"holder,omitempty"`
	Waiting      []Entry `json:"waiting"`
	WaitingTotal int     `json:"waiting_total"`
	Truncated    bool    `json:"truncated"`
}

// Snapshot is a bounded read of the queues.
type Snapshot struct {
	Scope     string      `json:"scope"`
	AsOf      time.Time   `json:"as_of"`
	Repos     []RepoQueue `json:"repos"`
	Truncated bool        `json:"truncated"`
}

// Reader is all the API needs. It has no mutating method: the queue cannot be reordered from outside.
type Reader interface {
	// Queue returns one repo (repo != "") or every non-empty repo, bounded by MaxRepos and MaxWaiting.
	Queue(ctx context.Context, repo string) Snapshot
	// Position returns the entry for a Work Order that holds or waits for a slot.
	Position(ctx context.Context, workOrderID string) (repo string, e Entry, ok bool)
}

// Ticket identifies one Enter call.
type Ticket struct{ t *ticket }

type ticket struct {
	repo       string
	id         string
	pr         int
	arrived    time.Time
	acquiredAt time.Time // zero while waiting
}

// Tracker is the in-memory Reader the Lander writes to. A nil *Tracker ignores writes.
type Tracker struct {
	Now func() time.Time // default time.Now

	mu    sync.Mutex
	repos map[string][]*ticket // arrival order; the holder, if any, has acquiredAt set
}

var _ Reader = (*Tracker)(nil)

// NewTracker returns an empty Tracker.
func NewTracker() *Tracker { return &Tracker{} }

func (k *Tracker) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}
	return time.Now()
}

// Enter registers a Work Order as waiting for repo's slot.
func (k *Tracker) Enter(repo, workOrderID string, pr int) Ticket {
	if k == nil {
		return Ticket{}
	}
	t := &ticket{repo: strings.ToLower(repo), id: workOrderID, pr: pr, arrived: k.now()}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.repos == nil {
		k.repos = map[string][]*ticket{}
	}
	k.repos[t.repo] = append(k.repos[t.repo], t)
	return Ticket{t}
}

// Acquired marks the ticket as the slot holder.
func (k *Tracker) Acquired(tk Ticket) {
	if k == nil || tk.t == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	tk.t.acquiredAt = k.now()
}

// Leave removes the ticket (released, cancelled or timed out). Safe to call twice.
func (k *Tracker) Leave(tk Ticket) {
	if k == nil || tk.t == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	list := k.repos[tk.t.repo]
	for i, t := range list {
		if t == tk.t {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(k.repos, tk.t.repo)
		return
	}
	k.repos[tk.t.repo] = list
}

// Queue implements Reader.
func (k *Tracker) Queue(_ context.Context, repo string) Snapshot {
	now := k.now()
	snap := Snapshot{Scope: Scope, AsOf: now.UTC(), Repos: []RepoQueue{}}
	k.mu.Lock()
	defer k.mu.Unlock()
	if repo != "" {
		snap.Repos = append(snap.Repos, k.view(strings.ToLower(repo), now))
		return snap
	}
	names := k.names()
	if len(names) > MaxRepos {
		names, snap.Truncated = names[:MaxRepos], true
	}
	for _, name := range names {
		snap.Repos = append(snap.Repos, k.view(name, now))
	}
	return snap
}

// Position implements Reader.
func (k *Tracker) Position(_ context.Context, workOrderID string) (string, Entry, bool) {
	now := k.now()
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, name := range k.names() {
		pos := 0
		for _, t := range k.repos[name] {
			if t.acquiredAt.IsZero() {
				pos++
			}
			if t.id == workOrderID {
				return name, entry(t, pos, now), true
			}
		}
	}
	return "", Entry{}, false
}

// names returns the queued repos sorted; k.mu is held.
func (k *Tracker) names() []string {
	names := make([]string, 0, len(k.repos))
	for name := range k.repos {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// view builds one repo's queue; k.mu is held.
func (k *Tracker) view(repo string, now time.Time) RepoQueue {
	rq := RepoQueue{Repo: repo, Waiting: []Entry{}}
	pos := 0
	for _, t := range k.repos[repo] {
		if !t.acquiredAt.IsZero() {
			e := entry(t, 0, now)
			rq.Holder = &e
			continue
		}
		pos++
		rq.WaitingTotal++
		if len(rq.Waiting) < MaxWaiting {
			rq.Waiting = append(rq.Waiting, entry(t, pos, now))
		} else {
			rq.Truncated = true
		}
	}
	return rq
}

func entry(t *ticket, pos int, now time.Time) Entry {
	if t.acquiredAt.IsZero() {
		return Entry{WorkOrderID: t.id, PR: t.pr, State: "waiting", Position: pos, Since: t.arrived.UTC(), WaitMS: now.Sub(t.arrived).Milliseconds()}
	}
	return Entry{WorkOrderID: t.id, PR: t.pr, State: "landing", Since: t.acquiredAt.UTC(),
		SlotWaitMS: t.acquiredAt.Sub(t.arrived).Milliseconds(), HeldMS: now.Sub(t.acquiredAt).Milliseconds()}
}
