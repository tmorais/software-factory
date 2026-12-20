// Package storetest is the contract every workorder.Store must pass. The
// memory store and the Postgres store (local-profile step 7) both run it, so
// the semantics the API and the playbook rely on cannot drift between them.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/workorder"
)

// Factory returns an empty Store. Each call must be isolated from the others.
type Factory func(t *testing.T) workorder.Store

// Fixture returns a Work Order whose JSON round trip is lossless (UTC
// CreatedAt, nil or non-empty slices), so stores that serialize can be
// compared field by field.
func Fixture(id string) workorder.WorkOrder {
	return workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            id,
		Tenant:        workorder.Tenant{Org: "payments", Team: "ledger", Project: "settlement-svc"},
		Target:        workorder.Target{Repo: "acme/settlement-svc", BaseBranch: "main"},
		WorkClass:     workorder.ClassDependencyUpgrade,
		AutonomyLevel: workorder.A3,
		IntentRef:     "aidlc://intent/42",
		Plan:          workorder.Plan{Units: []string{"bump x"}, VerificationCommand: "make verify"},
		Policy: workorder.Policy{
			RiskCeiling:    workorder.RiskLow,
			ForbiddenPaths: []string{"infra/prod/**"},
			Budget:         workorder.Budget{Tier: "$", MaxUSD: 40.5},
		},
		Evidence:   workorder.Evidence{AuditShards: []string{"s3://audit/1"}},
		Provenance: workorder.Provenance{RequestedBy: workorder.RequestSource("signal"), Principal: "agent://factory/upgrader@ledger"},
		CreatedAt:  time.Date(2026, 12, 11, 10, 30, 0, 123456789, time.UTC),
	}
}

type step struct {
	status workorder.Status
	runID  string
}

// Run executes the Store contract against stores built by newStore.
func Run(t *testing.T, newStore Factory) {
	ctx := context.Background()

	t.Run("CreateThenGet", func(t *testing.T) {
		s := newStore(t)
		before := time.Now().Add(-time.Second)
		rec, err := s.Create(ctx, Fixture("wo-1"))
		require.NoError(t, err)
		require.Equal(t, workorder.StatusAccepted, rec.Status)
		require.Empty(t, rec.RunID)
		require.Equal(t, Fixture("wo-1"), rec.WorkOrder)
		require.True(t, rec.UpdatedAt.After(before), "UpdatedAt %v", rec.UpdatedAt)

		got, err := s.Get(ctx, "wo-1")
		require.NoError(t, err)
		requireSameRecord(t, rec, got)
	})

	t.Run("DuplicateCreateConflicts", func(t *testing.T) {
		s := newStore(t)
		_, err := s.Create(ctx, Fixture("wo-dup"))
		require.NoError(t, err)
		require.NoError(t, s.SetStatus(ctx, "wo-dup", workorder.StatusRunning, "run-1"))
		_, err = s.Create(ctx, Fixture("wo-dup"))
		require.ErrorIs(t, err, workorder.ErrConflict)

		got, err := s.Get(ctx, "wo-dup")
		require.NoError(t, err)
		require.Equal(t, workorder.StatusRunning, got.Status, "a rejected Create must not reset the record")
		require.Equal(t, "run-1", got.RunID)
	})

	t.Run("ConcurrentCreateOneWins", func(t *testing.T) {
		s := newStore(t)
		const n = 8
		var ok, conflict atomic.Int32
		var wg sync.WaitGroup
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := s.Create(ctx, Fixture("wo-race"))
				switch {
				case err == nil:
					ok.Add(1)
				case errors.Is(err, workorder.ErrConflict):
					conflict.Add(1)
				default:
					t.Errorf("unexpected error: %v", err)
				}
			}()
		}
		wg.Wait()
		require.EqualValues(t, 1, ok.Load())
		require.EqualValues(t, n-1, conflict.Load())
	})

	t.Run("GetMissing", func(t *testing.T) {
		s := newStore(t)
		_, err := s.Get(ctx, "wo-nope")
		require.ErrorIs(t, err, workorder.ErrNotFound)
	})

	t.Run("SetStatusMissing", func(t *testing.T) {
		s := newStore(t)
		err := s.SetStatus(ctx, "wo-nope", workorder.StatusRunning, "run-1")
		require.ErrorIs(t, err, workorder.ErrNotFound)
		_, err = s.Get(ctx, "wo-nope")
		require.ErrorIs(t, err, workorder.ErrNotFound, "SetStatus must not create a record")
	})

	t.Run("SetStatusNeverRegresses", func(t *testing.T) {
		// spec: S160-2
		for _, tc := range []struct {
			name      string
			steps     []step
			wantState workorder.Status
			wantRunID string
		}{
			{"accepted keeps running", []step{{workorder.StatusRunning, ""}, {workorder.StatusAccepted, "run-1"}}, workorder.StatusRunning, "run-1"},
			{"accepted keeps awaiting-human", []step{{workorder.StatusAwaitingHuman, ""}, {workorder.StatusAccepted, ""}}, workorder.StatusAwaitingHuman, ""},
			{"terminal is final", []step{{workorder.StatusLanded, ""}, {workorder.StatusRunning, ""}, {workorder.StatusAccepted, ""}, {workorder.StatusFailed, ""}}, workorder.StatusLanded, ""},
			{"accepted to running", []step{{workorder.StatusAccepted, ""}, {workorder.StatusRunning, ""}}, workorder.StatusRunning, ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s := newStore(t)
				_, err := s.Create(ctx, Fixture("wo-r"))
				require.NoError(t, err)
				for _, st := range tc.steps {
					require.NoError(t, s.SetStatus(ctx, "wo-r", st.status, st.runID))
				}
				got, err := s.Get(ctx, "wo-r")
				require.NoError(t, err)
				require.Equal(t, tc.wantState, got.Status)
				require.Equal(t, tc.wantRunID, got.RunID)
			})
		}
	})

	t.Run("SetStatus", func(t *testing.T) {
		tests := []struct {
			name      string
			steps     []step
			wantState workorder.Status
			wantRunID string
		}{
			{"sets run id", []step{{workorder.StatusRunning, "run-1"}}, workorder.StatusRunning, "run-1"},
			{"empty run id keeps previous", []step{{workorder.StatusRunning, "run-1"}, {workorder.StatusLanded, ""}}, workorder.StatusLanded, "run-1"},
			{"non-empty run id overwrites", []step{{workorder.StatusRunning, "run-1"}, {workorder.StatusRunning, "run-2"}}, workorder.StatusRunning, "run-2"},
			{"status only", []step{{workorder.StatusFailed, ""}}, workorder.StatusFailed, ""},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				s := newStore(t)
				rec, err := s.Create(ctx, Fixture("wo-s"))
				require.NoError(t, err)
				for _, st := range tc.steps {
					require.NoError(t, s.SetStatus(ctx, "wo-s", st.status, st.runID))
				}
				got, err := s.Get(ctx, "wo-s")
				require.NoError(t, err)
				require.Equal(t, tc.wantState, got.Status)
				require.Equal(t, tc.wantRunID, got.RunID)
				require.Equal(t, Fixture("wo-s"), got.WorkOrder, "SetStatus must not touch the Work Order")
				require.False(t, got.UpdatedAt.Before(rec.UpdatedAt), "UpdatedAt went backwards: %v < %v", got.UpdatedAt, rec.UpdatedAt)
			})
		}
	})

	t.Run("RecordsAreIndependent", func(t *testing.T) {
		s := newStore(t)
		_, err := s.Create(ctx, Fixture("wo-a"))
		require.NoError(t, err)
		_, err = s.Create(ctx, Fixture("wo-b"))
		require.NoError(t, err)
		require.NoError(t, s.SetStatus(ctx, "wo-a", workorder.StatusHalted, "run-a"))
		b, err := s.Get(ctx, "wo-b")
		require.NoError(t, err)
		require.Equal(t, workorder.StatusAccepted, b.Status)
		require.Empty(t, b.RunID)
	})

	runList(t, newStore)
}

// runList is the List part of the contract.
func runList(t *testing.T, newStore Factory) {
	ctx := context.Background()
	t.Run("List", func(t *testing.T) {
		s := newStore(t)
		mk := func(id, repo string, class workorder.WorkClass) {
			wo := Fixture(id)
			wo.Target.Repo = repo
			wo.WorkClass = class
			_, err := s.Create(ctx, wo)
			require.NoError(t, err)
			time.Sleep(3 * time.Millisecond)
		}
		mk("wo-l-a", "acme/one", workorder.ClassDependencyUpgrade)
		mk("wo-l-b", "acme/two", workorder.ClassBugfix)
		mk("wo-l-c", "acme/one", workorder.ClassBugfix)
		// Touching a makes it the newest update.
		require.NoError(t, s.SetStatus(ctx, "wo-l-a", workorder.StatusLanded, "run-a"))

		ids := func(rs []workorder.Record) []string {
			out := []string{}
			for _, r := range rs {
				out = append(out, r.WorkOrder.ID)
			}
			return out
		}
		all, err := s.List(ctx, workorder.ListFilter{})
		require.NoError(t, err)
		require.Equal(t, []string{"wo-l-a", "wo-l-c", "wo-l-b"}, ids(all))
		require.Equal(t, workorder.StatusLanded, all[0].Status)
		require.Equal(t, "run-a", all[0].RunID)
		require.Equal(t, Fixture("wo-l-b").Policy, all[2].WorkOrder.Policy)

		cases := []struct {
			name string
			f    workorder.ListFilter
			want []string
		}{
			{"status", workorder.ListFilter{Status: workorder.StatusLanded}, []string{"wo-l-a"}},
			{"class", workorder.ListFilter{WorkClass: workorder.ClassBugfix}, []string{"wo-l-c", "wo-l-b"}},
			{"repo", workorder.ListFilter{Repo: "acme/one"}, []string{"wo-l-a", "wo-l-c"}},
			{"since", workorder.ListFilter{Since: all[1].UpdatedAt}, []string{"wo-l-a", "wo-l-c"}},
			{"no match", workorder.ListFilter{Status: workorder.StatusHalted}, []string{}},
			{"combined", workorder.ListFilter{Repo: "acme/one", WorkClass: workorder.ClassBugfix}, []string{"wo-l-c"}},
		}
		for _, tc := range cases {
			got, err := s.List(ctx, tc.f)
			require.NoError(t, err, tc.name)
			require.Equal(t, tc.want, ids(got), tc.name)
		}

		// Keyset paging walks the whole set once, in order.
		var walked []string
		var cur *workorder.ListCursor
		for range 5 {
			page, err := s.List(ctx, workorder.ListFilter{Limit: 2, After: cur})
			require.NoError(t, err)
			require.LessOrEqual(t, len(page), 2)
			if len(page) == 0 {
				break
			}
			walked = append(walked, ids(page)...)
			last := page[len(page)-1]
			cur = &workorder.ListCursor{UpdatedAt: last.UpdatedAt, ID: last.WorkOrder.ID}
		}
		require.Equal(t, []string{"wo-l-a", "wo-l-c", "wo-l-b"}, walked)
	})

	t.Run("ListLimitIsBounded", func(t *testing.T) {
		s := newStore(t)
		for i := 0; i < workorder.DefaultListLimit+3; i++ {
			_, err := s.Create(ctx, Fixture(fmt.Sprintf("wo-n-%03d", i)))
			require.NoError(t, err)
		}
		got, err := s.List(ctx, workorder.ListFilter{})
		require.NoError(t, err)
		require.Len(t, got, workorder.DefaultListLimit)
		got, err = s.List(ctx, workorder.ListFilter{Limit: 1_000_000})
		require.NoError(t, err)
		require.Len(t, got, workorder.DefaultListLimit+3) // below MaxListLimit, so all of them
	})

	// spec: S40-8 (the change feed behind GET /v1/events polls List(Since) and needs a status
	// change to move the record to the front, with a UpdatedAt that round-trips as a cursor).
	t.Run("ListSinceSeesStatusChange", func(t *testing.T) {
		s := newStore(t)
		a, err := s.Create(ctx, Fixture("wo-c-a"))
		require.NoError(t, err)
		_, err = s.Create(ctx, Fixture("wo-c-b"))
		require.NoError(t, err)
		require.NoError(t, s.SetStatus(ctx, "wo-c-a", workorder.StatusRunning, "run-1"))
		after, err := s.Get(ctx, "wo-c-a")
		require.NoError(t, err)
		require.True(t, after.UpdatedAt.After(a.UpdatedAt))

		got, err := s.List(ctx, workorder.ListFilter{Since: after.UpdatedAt})
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Equal(t, "wo-c-a", got[0].WorkOrder.ID)
		require.Equal(t, workorder.StatusRunning, got[0].Status)
		require.True(t, got[0].UpdatedAt.Equal(after.UpdatedAt))
	})
}

func requireSameRecord(t *testing.T, want, got workorder.Record) {
	t.Helper()
	require.Equal(t, want.WorkOrder, got.WorkOrder)
	require.Equal(t, want.Status, got.Status)
	require.Equal(t, want.RunID, got.RunID)
	require.True(t, want.UpdatedAt.Equal(got.UpdatedAt), "UpdatedAt: Create returned %v, Get returned %v", want.UpdatedAt, got.UpdatedAt)
}
