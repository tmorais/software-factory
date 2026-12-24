// Package intaketest is the contract every intake.Store passes (spec 278), and the fakes the
// intake tests share.
package intaketest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
)

// Target is the repo the test services may publish to.
const Target = "tmorais/factory-sandbox"

// Audit is a sink that records events and can refuse them.
type Audit struct {
	mu     sync.Mutex
	Down   atomic.Bool
	events []playbook.AuditEvent
}

// Emit implements playbook.AuditSink.
func (a *Audit) Emit(_ context.Context, ev playbook.AuditEvent) error {
	if a.Down.Load() {
		return errors.New("audit sink refuses writes")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, ev)
	return nil
}

// Events returns the stored events of one type (all of them for "").
func (a *Audit) Events(typ string) []playbook.AuditEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []playbook.AuditEvent
	for _, e := range a.events {
		if typ == "" || e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// Clock is a settable clock.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// Now returns the current test time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance moves the clock.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// Env is a Service with its fakes.
type Env struct {
	*intake.Service
	Audit *Audit
	Clock *Clock
}

// NewEnv wires a Service over store with the kill switch off.
func NewEnv(store intake.Store, issues intake.Issues) Env {
	a, c := &Audit{}, &Clock{t: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)}
	s := intake.New(store, a, killswitch.Static{}, issues, []string{Target}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.Now = c.Now
	return Env{Service: s, Audit: a, Clock: c}
}

// Signal is a valid manual signal; group may be empty.
func Signal(externalID, group string) intake.Signal {
	return intake.Signal{Source: intake.SourceManual, ExternalID: externalID, TargetRepo: Target,
		Title: "Export fails", Text: "raw feedback " + externalID, GroupKey: group}
}

// Record stores a signal that must succeed.
func (e Env) Record(t *testing.T, sig intake.Signal) string {
	t.Helper()
	id, _, err := e.Service.Record(context.Background(), sig)
	require.NoError(t, err)
	return id
}

// Candidate returns a candidate and its evidence.
func (e Env) Candidate(t *testing.T, id string) (intake.Candidate, []intake.Evidence) {
	t.Helper()
	c, ev, err := e.Get(context.Background(), id)
	require.NoError(t, err)
	return c, ev
}

// Act decides on the current revision.
func (e Env) Act(t *testing.T, id string, d intake.Decision) intake.Candidate {
	t.Helper()
	c, _ := e.Candidate(t, id)
	d.Revision = c.Revision
	out, err := e.Decide(context.Background(), id, d)
	require.NoError(t, err)
	return out
}

// Approval is a valid approve decision.
func Approval() intake.Decision {
	return intake.Decision{Action: intake.ActionApprove, Title: "Fix the export", Body: "The export fails.\n\nSteps: …",
		WorkClass: "bugfix", TargetRepo: Target}
}

// Run is the store contract. newStore returns an empty store.
func Run(t *testing.T, newStore func(*testing.T) intake.Store) {
	ctx := context.Background()
	env := func(t *testing.T) Env { return NewEnv(newStore(t), nil) }

	t.Run("ConditionalWrites", func(t *testing.T) {
		s := newStore(t)
		a, b := intake.Item{Partition: "k", ID: "a", Doc: []byte(`{"n":1}`)}, intake.Item{Partition: "k", ID: "b", Doc: []byte(`{}`)}
		_, err := s.Get(ctx, "k", "a")
		require.ErrorIs(t, err, intake.ErrNotFound)
		require.NoError(t, s.Write(ctx, a))
		it, err := s.Get(ctx, "k", "a")
		require.NoError(t, err)
		require.EqualValues(t, 1, it.Version)
		require.JSONEq(t, `{"n":1}`, string(it.Doc))
		// One failed condition cancels the whole write.
		require.ErrorIs(t, s.Write(ctx, b, a), intake.ErrConflict)
		_, err = s.Get(ctx, "k", "b")
		require.ErrorIs(t, err, intake.ErrNotFound)
		require.NoError(t, s.Write(ctx, it))
		require.ErrorIs(t, s.Write(ctx, it), intake.ErrConflict, "the version moved")
	})

	t.Run("ListOrderAndPaging", func(t *testing.T) {
		s := newStore(t)
		for _, id := range []string{"b", "c", "a"} {
			require.NoError(t, s.Write(ctx, intake.Item{Partition: "p", ID: id, Doc: []byte(`{}`)}))
		}
		require.NoError(t, s.Write(ctx, intake.Item{Partition: "other", ID: "z", Doc: []byte(`{}`)}))
		page, err := s.List(ctx, "p", "", 2) // read right after the writes: no lag is allowed
		require.NoError(t, err)
		require.Len(t, page, 2)
		require.Equal(t, []string{"a", "b"}, []string{page[0].ID, page[1].ID})
		require.EqualValues(t, 1, page[0].Version)
		page, err = s.List(ctx, "p", "b", 2)
		require.NoError(t, err)
		require.Len(t, page, 1)
		require.Equal(t, "c", page[0].ID)
	})

	t.Run("RecordSignal", func(t *testing.T) { // spec: S278-1
		e := env(t)
		id, created, err := e.Service.Record(ctx, Signal("e1", ""))
		require.NoError(t, err)
		require.True(t, created)
		c, ev := e.Candidate(t, id)
		require.Equal(t, intake.StateNew, c.State)
		require.Equal(t, 1, c.Signals)
		require.Len(t, ev, 1)
		all, _, err := e.List(ctx, "", 0, "")
		require.NoError(t, err)
		require.Len(t, all, 1)
		require.Len(t, e.Audit.Events("intake.signal-recorded"), 1)
	})

	t.Run("SameSignalTwice", func(t *testing.T) { // spec: S278-2
		e := env(t)
		first := e.Record(t, Signal("e1", ""))
		id, created, err := e.Service.Record(ctx, Signal("e1", ""))
		require.NoError(t, err)
		require.False(t, created)
		require.Equal(t, first, id)
		c, _ := e.Candidate(t, id)
		require.Equal(t, 1, c.Signals)
	})

	t.Run("ConcurrentReports", func(t *testing.T) { // spec: S278-3
		e := env(t)
		var wg sync.WaitGroup
		ids := make([]string, 20)
		errs := make([]error, 20)
		for i := range ids {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ids[i], _, errs[i] = e.Service.Record(ctx, Signal(fmt.Sprint("e", i), "export"))
			}()
		}
		wg.Wait()
		for i := range ids {
			require.NoError(t, errs[i])
			require.Equal(t, ids[0], ids[i])
		}
		c, ev := e.Candidate(t, ids[0])
		require.Equal(t, 20, c.Signals)
		require.Len(t, ev, 20)
		all, _, err := e.List(ctx, "", 0, "")
		require.NoError(t, err)
		require.Len(t, all, 1)
	})

	t.Run("StaleRevision", func(t *testing.T) { // spec: S278-5
		e := env(t)
		id := e.Record(t, Signal("e1", "export"))
		read, _ := e.Candidate(t, id)
		e.Record(t, Signal("e2", "export"))
		d := Approval()
		d.Revision = read.Revision
		_, err := e.Decide(ctx, id, d)
		require.ErrorIs(t, err, intake.ErrStale)
		c, _ := e.Candidate(t, id)
		require.Equal(t, intake.StateNew, c.State)
		require.Nil(t, c.Approval)
	})

	t.Run("PrivateEvidenceWithdrawsTheApproval", func(t *testing.T) { // spec: S278-22
		e := env(t)
		private := func(externalID, group string) intake.Signal {
			sig := Signal(externalID, group)
			sig.Private = true
			return sig
		}
		requireWithdrawn := func(id string) {
			t.Helper()
			c, _ := e.Candidate(t, id)
			require.Equal(t, intake.StateNew, c.State)
			require.True(t, c.Private)
			require.Nil(t, c.Approval)
			d := Approval()
			d.Revision = c.Revision
			_, err := e.Decide(ctx, id, d)
			require.ErrorIs(t, err, intake.ErrPrivate)
		}

		id := e.Record(t, Signal("e1", "export"))
		sha := e.Act(t, id, Approval()).Approval.SHA256
		require.Equal(t, id, e.Record(t, private("p1", "export")))
		requireWithdrawn(id)
		events := e.Audit.Events("intake.approval-withdrawn")
		require.Len(t, events, 1)
		require.Equal(t, sha, events[0].Attrs["sha256"])

		// A private duplicate brings private evidence too.
		target := e.Record(t, Signal("e2", "other"))
		e.Act(t, target, Approval())
		from := e.Record(t, private("p2", ""))
		e.Act(t, from, intake.Decision{Action: intake.ActionDuplicate, Of: target})
		requireWithdrawn(target)
	})

	t.Run("RepeatedSignalMarkedPrivate", func(t *testing.T) { // spec: S278-27
		e := env(t)
		id := e.Record(t, Signal("e1", "export"))
		sha := e.Act(t, id, Approval()).Approval.SHA256
		before, _ := e.Candidate(t, id)

		again := Signal("e1", "export")
		again.Private = true
		for range 2 { // the second time changes nothing
			got, created, err := e.Service.Record(ctx, again)
			require.NoError(t, err)
			require.False(t, created)
			require.Equal(t, id, got)
		}
		c, ev := e.Candidate(t, id)
		require.Equal(t, intake.StateNew, c.State)
		require.True(t, c.Private)
		require.Nil(t, c.Approval)
		require.Equal(t, before.Revision+1, c.Revision)
		require.Equal(t, 1, c.Signals, "the same signal is not counted twice")
		require.Len(t, ev, 1)
		events := e.Audit.Events("intake.approval-withdrawn")
		require.Len(t, events, 1)
		require.Equal(t, sha, events[0].Attrs["sha256"])

		e.Record(t, Signal("e1", "export")) // without private: it stays private
		c, _ = e.Candidate(t, id)
		require.True(t, c.Private)

		// A signal whose candidate was merged marks the survivor.
		from, target := e.Record(t, Signal("e2", "")), e.Record(t, Signal("e3", ""))
		e.Act(t, from, intake.Decision{Action: intake.ActionDuplicate, Of: target})
		again = Signal("e2", "")
		again.Private = true
		e.Record(t, again)
		c, _ = e.Candidate(t, target)
		require.True(t, c.Private)
	})

	t.Run("DeclinedStaysDeclined", func(t *testing.T) { // spec: S278-13
		e := env(t)
		id := e.Record(t, Signal("e1", "export"))
		e.Act(t, id, intake.Decision{Action: intake.ActionDecline, Reason: "by design"})
		require.Equal(t, id, e.Record(t, Signal("e2", "export")))
		c, _ := e.Candidate(t, id)
		require.Equal(t, intake.StateDeclined, c.State)
		require.Equal(t, 2, c.Signals)
	})

	t.Run("DuplicateAndSnoozed", func(t *testing.T) { // spec: S278-14
		e := env(t)
		a := e.Record(t, Signal("a1", "a"))
		b := e.Record(t, Signal("b1", "b"))
		c := e.Record(t, Signal("c1", "c"))
		e.Act(t, b, intake.Decision{Action: intake.ActionDuplicate, Of: a})
		e.Act(t, c, intake.Decision{Action: intake.ActionSnooze, Until: e.Clock.Now().Add(time.Hour).Format(time.RFC3339)})

		require.Equal(t, a, e.Record(t, Signal("b2", "b")), "new evidence for B goes to A")
		got, ev := e.Candidate(t, a)
		require.Equal(t, 3, got.Signals)
		require.Len(t, ev, 3, "A shows B's earlier and new evidence")

		require.Equal(t, c, e.Record(t, Signal("c2", "c")))
		snoozed, _ := e.Candidate(t, c)
		require.Equal(t, intake.StateNew, snoozed.State)
		require.Nil(t, snoozed.Until)

		// A duplicate cannot be a target, so chains cannot loop.
		av, _ := e.Candidate(t, a)
		_, err := e.Decide(ctx, a, intake.Decision{Action: intake.ActionDuplicate, Of: b, Revision: av.Revision})
		require.ErrorIs(t, err, intake.ErrState)
	})

	t.Run("SnoozeExpires", func(t *testing.T) {
		e := env(t)
		id := e.Record(t, Signal("e1", ""))
		e.Act(t, id, intake.Decision{Action: intake.ActionSnooze, Until: e.Clock.Now().Add(time.Hour).Format(time.RFC3339)})
		require.NoError(t, e.Tick(ctx))
		c, _ := e.Candidate(t, id)
		require.Equal(t, intake.StateSnoozed, c.State)
		e.Clock.Advance(2 * time.Hour)
		require.NoError(t, e.Tick(ctx))
		c, _ = e.Candidate(t, id)
		require.Equal(t, intake.StateNew, c.State)
	})

	t.Run("Purge", func(t *testing.T) { // spec: S278-15
		e := env(t)
		sig := Signal("e1", "export")
		sig.URL = "https://example.test/ticket/1"
		id := e.Record(t, sig)
		dup := e.Record(t, Signal("d1", "dup"))
		e.Act(t, dup, intake.Decision{Action: intake.ActionDuplicate, Of: id})
		e.Act(t, id, intake.Decision{Action: intake.ActionDecline, Reason: "customer detail"})
		before, _ := e.Candidate(t, id)

		e.Clock.Advance(intake.PurgeAfter - time.Hour)
		require.NoError(t, e.Tick(ctx))
		c, _ := e.Candidate(t, id)
		require.False(t, c.Purged, "not due yet")

		e.Clock.Advance(25 * time.Hour)
		require.NoError(t, e.Tick(ctx))
		c, ev := e.Candidate(t, id)
		require.True(t, c.Purged)
		require.Empty(t, c.Title+c.Reason)
		require.Equal(t, before.Fingerprint, c.Fingerprint)
		require.Len(t, ev, 2)
		for _, v := range ev {
			require.Empty(t, v.Title+v.Text+v.URL)
			require.NotEmpty(t, v.ExternalID)
		}
		d, _ := e.Candidate(t, dup)
		require.Empty(t, d.Title)
		require.Len(t, e.Audit.Events("intake.purged"), 1)

		again, created, err := e.Service.Record(ctx, sig)
		require.NoError(t, err)
		require.False(t, created)
		require.Equal(t, id, again)
		// A new signal of the same problem is counted without keeping its text.
		require.Equal(t, id, e.Record(t, Signal("e2", "export")))
		c, ev = e.Candidate(t, id)
		require.Equal(t, 3, c.Signals)
		require.Len(t, ev, 2)
	})

	t.Run("DailyCap", func(t *testing.T) { // spec: S278-19
		e := env(t)
		for i := range intake.MaxNewPerDay {
			e.Record(t, Signal(fmt.Sprint("e", i), fmt.Sprint("g", i)))
		}
		_, _, err := e.Service.Record(ctx, Signal("over", "new-group"))
		require.ErrorIs(t, err, intake.ErrCap)
		_, _, err = e.Service.Record(ctx, Signal("over2", ""))
		require.ErrorIs(t, err, intake.ErrCap)
		e.Record(t, Signal("more", "g0")) // evidence for an existing candidate
		e.Clock.Advance(24 * time.Hour)
		e.Record(t, Signal("over", "new-group"))
	})

	t.Run("LargestTextAndApproval", func(t *testing.T) { // the bounds hold on every engine
		e := env(t)
		sig := Signal("e1", "")
		sig.Text = strings.Repeat("<\x00\x1b&", intake.MaxText/4)
		id := e.Record(t, sig)
		_, ev := e.Candidate(t, id)
		require.Equal(t, sig.Text, ev[0].Text)
		d := Approval()
		d.Body = strings.Repeat("<&\"\\", 16000)
		require.Equal(t, intake.StateApproved, e.Act(t, id, d).State)
	})

	t.Run("ListByStateAndCursor", func(t *testing.T) {
		e := env(t)
		var ids []string
		for i := range 5 {
			ids = append(ids, e.Record(t, Signal(fmt.Sprint("e", i), "")))
			e.Clock.Advance(time.Second)
		}
		e.Act(t, ids[0], intake.Decision{Action: intake.ActionNeedsInfo, Reason: "which format?"})
		page, next, err := e.List(ctx, intake.StateNew, 3, "")
		require.NoError(t, err)
		require.Len(t, page, 3)
		require.Equal(t, ids[4], page[0].ID, "newest update first")
		page, next, err = e.List(ctx, intake.StateNew, 3, next)
		require.NoError(t, err)
		require.Len(t, page, 1)
		require.Empty(t, next)
	})
}
